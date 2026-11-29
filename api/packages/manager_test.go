package packages

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	names := []string{}
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		writer, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = writer.Write([]byte(files[name]))
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

type fixture struct {
	manager *Manager
	bodies  map[string][]byte
	probed  []string
}

func setup(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{bodies: map[string][]byte{}}
	f.bodies["tool.zip"] = zipOf(t, map[string]string{
		"tool-1.0/bin/tool.exe": "the tool", "tool-1.0/bin/probe.exe": "the probe",
		"tool-1.0/bin/extra.exe": "not wanted", "tool-1.0/LICENSE": "free",
	})
	f.bodies["core.zip"] = zipOf(t, map[string]string{"split.exe": "splitter", "../../outside.dll": "sneaky"})
	f.bodies["gpu.zip"] = zipOf(t, map[string]string{"gpu.dll": "graphics"})
	f.bodies["model.bin"] = []byte("weights")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := f.bodies[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(server.Close)
	file := func(name string) Download {
		return Download{Name: name, URL: server.URL + "/" + name, Bytes: int64(len(f.bodies[name])), SHA256: digest(f.bodies[name])}
	}
	m := New(t.TempDir())
	m.GOOS = "windows"
	m.Client = server.Client()
	m.Validate = func(*url.URL) error { return nil }
	m.LookPath = func(string) (string, error) { return "", errors.New("not on PATH") }
	m.Probe = func(_ context.Context, program string, args []string) error {
		f.probed = append(f.probed, filepath.Base(program)+" "+strings.Join(args, " "))
		return nil
	}
	m.Specs = []Spec{
		{ID: "tool", Name: "Tool", Version: "1.0", Layout: LayoutPick, Files: []Download{file("tool.zip")},
			Keep: []string{"tool.exe", "probe.exe", "LICENSE"}, Required: []string{"tool.exe", "probe.exe"},
			Programs: []string{"tool", "probe"}, Probe: []string{"tool", "--version"}},
		{ID: Engine, Name: "Engine", Version: "2", Layout: LayoutFlat, Files: []Download{file("core.zip"), file("gpu.zip")},
			Required: []string{"split.exe"}, Programs: []string{"split"}},
		{ID: "model", Name: "Model", Version: "1", Layout: LayoutSingle, Files: []Download{file("model.bin")}, Required: []string{"model.bin"}},
	}
	f.manager = m
	return f
}

func quiet(string, int64, int64) {}

func leftovers(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func TestInstallingKeepsOnlyTheWantedFilesAndProbesTheProgram(t *testing.T) {
	f := setup(t)
	phases := []string{}
	err := f.manager.Install(context.Background(), "tool", func(phase string, _, _ int64) {
		if len(phases) == 0 || phases[len(phases)-1] != phase {
			phases = append(phases, phase)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	found := f.manager.Locate("tool")
	if found.Where != FromApp || found.Outdated || filepath.Base(found.Programs["probe"]) != "probe.exe" {
		t.Fatalf("%+v", found)
	}
	if data, _ := os.ReadFile(found.Programs["tool"]); string(data) != "the tool" {
		t.Fatalf("%q", data)
	}
	if got := leftovers(t, filepath.Join(f.manager.Dir, "tool")); !slices.Equal(got, []string{"LICENSE", "installed.json", "probe.exe", "tool.exe"}) {
		t.Fatalf("%v", got)
	}
	if !slices.Equal(f.probed, []string{"tool.exe --version"}) || !slices.Equal(phases, []string{PhaseDownloading, PhaseUnpacking, PhaseChecking}) {
		t.Fatalf("%v %v", f.probed, phases)
	}
	if got := leftovers(t, f.manager.Dir); !slices.Equal(got, []string{"tool"}) {
		t.Fatalf("%v", got)
	}
	if f.manager.DiskBytes("tool") <= 0 {
		t.Fatal("no size")
	}
}

func TestAWrongChecksumInstallsNothing(t *testing.T) {
	f := setup(t)
	f.bodies["model.bin"] = []byte("WEIGHTS")
	err := f.manager.Install(context.Background(), "model", quiet)
	if err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("%v", err)
	}
	if got := leftovers(t, f.manager.Dir); len(got) != 0 || f.manager.Locate("model").Where != Missing {
		t.Fatalf("%v", got)
	}
}

func TestAProgramThatDoesNotRunIsNotInstalled(t *testing.T) {
	f := setup(t)
	f.manager.Probe = func(context.Context, string, []string) error { return errors.New("missing library") }
	err := f.manager.Install(context.Background(), "tool", quiet)
	if err == nil || !strings.Contains(err.Error(), "does not run") || f.manager.Locate("tool").Where != Missing {
		t.Fatalf("%v", err)
	}
}

func TestSeveralArchivesUnpackTogetherAndStayInside(t *testing.T) {
	f := setup(t)
	if err := f.manager.Install(context.Background(), Engine, quiet); err != nil {
		t.Fatal(err)
	}
	if got := leftovers(t, filepath.Join(f.manager.Dir, Engine)); !slices.Equal(got, []string{"gpu.dll", "installed.json", "outside.dll", "split.exe"}) {
		t.Fatalf("%v", got)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(f.manager.Dir), "outside.dll")); err == nil {
		t.Fatal("a file escaped")
	}
	if f.manager.ModelPath(Engine) == "" || f.manager.Program(Engine, "split") == "" {
		t.Fatal("not located")
	}
}

func TestInstallingFromFilesNeedsTheExactOnes(t *testing.T) {
	f := setup(t)
	folder := t.TempDir()
	save := func(name string, data []byte) string {
		path := filepath.Join(folder, name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	core, gpu := save("renamed core.zip", f.bodies["core.zip"]), save("gpu.zip", f.bodies["gpu.zip"])
	other := save("other.zip", []byte("something else"))
	if err := f.manager.InstallFrom(context.Background(), Engine, []string{other}, quiet); err == nil || !strings.Contains(err.Error(), "not one of the files") {
		t.Fatalf("%v", err)
	}
	if err := f.manager.InstallFrom(context.Background(), Engine, []string{core}, quiet); err == nil || !strings.Contains(err.Error(), "gpu.zip") {
		t.Fatalf("%v", err)
	}
	if err := f.manager.InstallFrom(context.Background(), Engine, []string{gpu, core}, quiet); err != nil {
		t.Fatal(err)
	}
	model := save("model.bin", f.bodies["model.bin"])
	if err := f.manager.InstallFrom(context.Background(), "model", []string{model}, quiet); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{core, gpu, model} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("the chosen file was moved: %v", err)
		}
	}
}

func TestYourOwnCopyComesFirstAndIsRemembered(t *testing.T) {
	f := setup(t)
	if err := f.manager.Install(context.Background(), "tool", quiet); err != nil {
		t.Fatal(err)
	}
	mine := t.TempDir()
	if err := os.WriteFile(filepath.Join(mine, "tool.exe"), []byte("mine"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := f.manager.UseOwn("tool", mine); err == nil || !strings.Contains(err.Error(), "probe.exe") {
		t.Fatalf("%v", err)
	}
	if err := os.WriteFile(filepath.Join(mine, "probe.exe"), []byte("mine"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := f.manager.UseOwn("tool", filepath.Join(mine, "tool.exe")); err != nil {
		t.Fatal(err)
	}
	again := New(f.manager.Dir)
	again.GOOS, again.Specs = "windows", f.manager.Specs
	if found := again.Locate("tool"); found.Where != FromOwn || filepath.Dir(found.Programs["probe"]) != mine {
		t.Fatalf("%+v", found)
	}
	if err := again.ForgetOwn("tool"); err != nil {
		t.Fatal(err)
	}
	if again.Locate("tool").Where != FromApp {
		t.Fatal("did not go back to the installed copy")
	}
	if err := f.manager.UseOwn("model", mine); err == nil {
		t.Fatal("a model cannot be swapped for your own")
	}
}

func TestProgramsOnThePathAreUsedWhenNothingElseIs(t *testing.T) {
	f := setup(t)
	f.manager.LookPath = func(name string) (string, error) { return filepath.Join("/usr/bin", name), nil }
	if found := f.manager.Locate("tool"); found.Where != FromSystem || found.Programs["probe"] == "" {
		t.Fatalf("%+v", found)
	}
	if f.manager.Locate(Engine).Where != Missing {
		t.Fatal("the engine must only come from the app or a chosen copy")
	}
}

func TestAnOlderInstallIsMarkedForUpdateAndCanBeRemoved(t *testing.T) {
	f := setup(t)
	if err := f.manager.Install(context.Background(), "model", quiet); err != nil {
		t.Fatal(err)
	}
	f.manager.Specs[2].Version = "2"
	if found := f.manager.Locate("model"); found.Where != FromApp || !found.Outdated {
		t.Fatalf("%+v", found)
	}
	if err := f.manager.Remove("model"); err != nil {
		t.Fatal(err)
	}
	if f.manager.Locate("model").Where != Missing || len(leftovers(t, f.manager.Dir)) != 0 {
		t.Fatal("still there")
	}
	if err := f.manager.Remove("model"); err != nil {
		t.Fatal("removing twice is fine")
	}
	if err := f.manager.Remove("../.."); err == nil {
		t.Fatal("only known packages can be removed")
	}
}

func TestOnlyTrustedHttpsHostsAreAccepted(t *testing.T) {
	for address, want := range map[string]bool{
		"https://github.com/a/b": true, "https://objects.githubusercontent.com/x": true, "https://huggingface.co/m": true,
		"https://cas-bridge.xethub.hf.co/x": true, "http://github.com/a": false, "https://github.com.evil.example/a": false,
		"https://evilhuggingface.co/a": false, "https://example.com/ffmpeg.zip": false,
	} {
		u, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		if got := TrustedHost(u) == nil; got != want {
			t.Errorf("%s: %v", address, got)
		}
	}
}

func TestEveryCatalogDownloadIsPinned(t *testing.T) {
	sha := regexp.MustCompile(`^[0-9a-f]{64}$`)
	for _, system := range []string{"windows/amd64", "windows/arm64", "linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64"} {
		goos, goarch, _ := strings.Cut(system, "/")
		seen := map[string]bool{}
		for _, spec := range Catalog(goos, goarch) {
			if seen[spec.ID] || spec.Name == "" || spec.Purpose == "" || spec.Licence == "" || !strings.HasPrefix(spec.Source, "https://") {
				t.Errorf("%s %s is incomplete", system, spec.ID)
			}
			seen[spec.ID] = true
			if len(spec.Files) == 0 {
				if spec.Hint == "" {
					t.Errorf("%s %s has no download and no hint", system, spec.ID)
				}
				continue
			}
			if len(spec.Required) == 0 || spec.Version == "" {
				t.Errorf("%s %s has nothing to check", system, spec.ID)
			}
			for _, file := range spec.Files {
				u, err := url.Parse(file.URL)
				if err != nil || TrustedHost(u) != nil || !sha.MatchString(file.SHA256) || file.Bytes <= 0 {
					t.Errorf("%s %s %s is not pinned", system, spec.ID, file.Name)
				}
				if strings.Contains(file.URL, "/latest/") || strings.Contains(file.URL, "/resolve/main/") {
					t.Errorf("%s %s follows a moving address", system, spec.ID)
				}
			}
		}
	}
}
