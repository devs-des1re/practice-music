package stems

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func modelRig(t *testing.T, serve string, status int) *Model {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(serve))
	}))
	t.Cleanup(server.Close)
	sum := sha256.Sum256([]byte("the real model"))
	model := NewModel(filepath.Join(t.TempDir(), "models"))
	model.URL, model.Size, model.Digest = server.URL, int64(len("the real model")), hex.EncodeToString(sum[:])
	model.ValidateURL = func(*url.URL) error { return nil }
	return model
}

func TestTheModelIsInstalledOnlyWhenItMatches(t *testing.T) {
	good := modelRig(t, "the real model", http.StatusOK)
	var last int64
	good.OnProgress = func(done int64) { last = done }
	if good.Installed() {
		t.Fatal("nothing should be installed yet")
	}
	if err := good.Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !good.Installed() || last != good.Size {
		t.Fatalf("installed %v, progress %d", good.Installed(), last)
	}
	if err := good.Remove(); err != nil || good.Installed() {
		t.Fatalf("%v", err)
	}
	for name, body := range map[string]string{"changed": "the fake model", "short": "the real", "long": "the real model and more"} {
		bad := modelRig(t, body, http.StatusOK)
		if err := bad.Install(context.Background()); err == nil {
			t.Fatalf("%s was accepted", name)
		}
		left, _ := os.ReadDir(bad.Dir)
		if bad.Installed() || len(left) != 0 {
			t.Fatalf("%s left %d files", name, len(left))
		}
	}
	if err := modelRig(t, "x", http.StatusNotFound).Install(context.Background()); err == nil {
		t.Fatal("a missing file must fail")
	}
}

func TestACancelledDownloadLeavesNothing(t *testing.T) {
	model := modelRig(t, "the real model", http.StatusOK)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := model.Install(ctx); err == nil || model.Installed() {
		t.Fatal("a cancelled download must not install")
	}
}

func TestOnlyHuggingFaceAddressesAreTrusted(t *testing.T) {
	for address, ok := range map[string]bool{
		ModelURL:                               true,
		"https://cas-bridge.xethub.hf.co/x":    true,
		"https://cdn-lfs.huggingface.co/x":     true,
		"http://huggingface.co/x":              false,
		"https://huggingface.co.evil.test/x":   false,
		"https://evilhf.co/x":                  false,
		"https://example.com/huggingface.co/x": false,
	} {
		parsed, err := url.Parse(address)
		if err != nil || (requireHuggingFace(parsed) == nil) != ok {
			t.Errorf("%s: expected trusted=%v", address, ok)
		}
	}
	if !strings.Contains(ModelURL, ModelCommit) || len(ModelDigest) != 64 {
		t.Fatal("the model must be pinned to one version and digest")
	}
}

func TestProgressLinesAreFollowed(t *testing.T) {
	var seen []string
	final, err := Follow(strings.NewReader("noise\n{\"stage\":\"reading\"}\n{\"stage\":\"separating\",\"done\":1,\"total\":2}\n{\"stage\":\"done\",\"frames\":9}\n"), func(p Progress) {
		seen = append(seen, p.Stage)
	})
	if err != nil || final.Frames != 9 || strings.Join(seen, ",") != "reading,separating" {
		t.Fatalf("%v %+v %v", err, final, seen)
	}
}

func fakeStems(t *testing.T, folder string, frames int) {
	t.Helper()
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range Names {
		if err := os.WriteFile(filepath.Join(folder, name+".wav"), make([]byte, wavHeaderSize+frames*4), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInstrumentsAreKeptUntilTheSongOrModelChanges(t *testing.T) {
	cache := Cache{Root: t.TempDir(), Model: "v1"}
	song := filepath.Join(t.TempDir(), "Song.wav")
	if err := os.WriteFile(song, []byte("audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := Describe(song)
	if err != nil {
		t.Fatal(err)
	}
	if err := cache.Commit(before, 10); err == nil {
		t.Fatal("nothing was separated yet")
	}
	fakeStems(t, cache.Working(song), 10)
	if _, ok := cache.Ready(song); ok {
		t.Fatal("unfinished work must not count")
	}
	if err := cache.Commit(before, 10); err != nil {
		t.Fatal(err)
	}
	folder, ok := cache.Ready(song)
	if !ok || folder != cache.Folder(song) {
		t.Fatal("expected ready instruments")
	}
	if _, ok := (Cache{Root: cache.Root, Model: "v2"}).Ready(song); ok {
		t.Fatal("another model needs new instruments")
	}
	mix := FlatMix()
	mix[0] = Channel{DB: -60, Mute: true}
	if err := cache.SaveMix(song, mix); err != nil {
		t.Fatal(err)
	}
	fakeStems(t, cache.Working(song), 10)
	if err := cache.Commit(before, 10); err != nil || !cache.Mix(song)[0].Mute {
		t.Fatalf("separating again keeps the mix: %v", err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(song, later, later); err != nil {
		t.Fatal(err)
	}
	if _, ok := cache.Ready(song); ok {
		t.Fatal("a changed song needs new instruments")
	}
	fakeStems(t, cache.Working(song), 3)
	cache.Sweep()
	if _, err := os.Stat(cache.Working(song)); !os.IsNotExist(err) {
		t.Fatal("half finished work should be swept")
	}
	if err := cache.Remove(song); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Fatal("expected the instruments to be removed")
	}
	if _, err := os.Stat(song); err != nil {
		t.Fatal("the song itself must be left alone")
	}
}

func TestMixesAreAlwaysSixSensibleChannels(t *testing.T) {
	out := CleanMix([]Channel{{DB: 99}, {DB: -400, Solo: true}, {DB: math.NaN()}})
	if len(out) != 6 || out[0].DB != MaxDB || out[1].DB != OffDB || !out[1].Solo || out[2].DB != 0 || out[5].DB != 0 {
		t.Fatalf("%+v", out)
	}
}
