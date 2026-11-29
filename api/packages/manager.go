package packages

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"practice-music/api/persist"
	"practice-music/api/refusal"
)

type Where string

const (
	FromApp    Where = "app"
	FromOwn    Where = "own"
	FromSystem Where = "system"
	Missing    Where = ""
)

const (
	PhaseDownloading = "downloading"
	PhaseChecking    = "checking"
	PhaseUnpacking   = "unpacking"

	markerName    = "installed.json"
	ownName       = "own.json"
	maxUnpacked   = int64(2) << 30
	maxZipEntries = 2000
	stagingPrefix = ".s-"
	renameTries   = 40
	renamePause   = 250 * time.Millisecond
)

type Found struct {
	Where    Where
	Folder   string
	Programs map[string]string
	Files    map[string]string
	Outdated bool
}

type marker struct {
	Version string            `json:"version"`
	Files   map[string]string `json:"files"`
}

type Progress func(phase string, done, total int64)

type Manager struct {
	Dir      string
	GOOS     string
	Specs    []Spec
	Client   *http.Client
	Validate func(*url.URL) error
	LookPath func(string) (string, error)
	Probe    func(ctx context.Context, program string, args []string) error
	Unpack   func(ctx context.Context, installer, target string) error

	mu   sync.Mutex
	own  map[string]string
	busy map[string]bool
}

func New(dir string) *Manager {
	m := &Manager{
		Dir:      dir,
		GOOS:     runtime.GOOS,
		Specs:    Catalog(runtime.GOOS, runtime.GOARCH),
		Client:   &http.Client{Timeout: 2 * time.Hour},
		Validate: TrustedHost,
		LookPath: exec.LookPath,
		Probe:    runProbe,
		Unpack:   unpackInstaller,
		own:      map[string]string{},
		busy:     map[string]bool{},
	}
	saved := map[string]string{}
	if found, err := persist.Load(filepath.Join(dir, ownName), &saved); err == nil && found && saved != nil {
		m.own = saved
	}
	return m
}

func TrustedHost(u *url.URL) error {
	host := strings.ToLower(u.Hostname())
	trusted := host == "github.com" || host == "huggingface.co" ||
		strings.HasSuffix(host, ".githubusercontent.com") || strings.HasSuffix(host, ".huggingface.co") ||
		strings.HasSuffix(host, ".hf.co")
	if u.Scheme != "https" || !trusted {
		return fmt.Errorf("refusing to download from %s", u.Host)
	}
	return nil
}

func runProbe(ctx context.Context, program string, args []string) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, program, args...)
	hideWindow(command)
	output, err := command.CombinedOutput()
	if err != nil {
		text := strings.TrimSpace(string(output))
		if len(text) > 300 {
			text = text[len(text)-300:]
		}
		return fmt.Errorf("%w %s", err, text)
	}
	return nil
}

func (m *Manager) Spec(id string) (Spec, bool) {
	at := slices.IndexFunc(m.Specs, func(s Spec) bool { return s.ID == id })
	if at < 0 {
		return Spec{}, false
	}
	return m.Specs[at], true
}

func (m *Manager) folder(id string) string { return filepath.Join(m.Dir, id) }

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func (m *Manager) programName(name string) string { return exe(m.GOOS, name) }

func (m *Manager) ownPrograms(spec Spec, path string) (map[string]string, error) {
	if len(spec.Programs) == 0 {
		return nil, errors.New("this package has no program of its own to point at")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("%s cannot be found", path)
	}
	folder := path
	programs := map[string]string{}
	if !info.IsDir() {
		folder = filepath.Dir(path)
		base := strings.TrimSuffix(strings.ToLower(filepath.Base(path)), ".exe")
		at := slices.IndexFunc(spec.Programs, func(p string) bool { return strings.HasPrefix(base, strings.ToLower(p)) })
		if at < 0 {
			return nil, fmt.Errorf("that does not look like %s", spec.Programs[0])
		}
		programs[spec.Programs[at]] = path
	}
	for _, program := range spec.Programs {
		if programs[program] != "" {
			continue
		}
		candidate := filepath.Join(folder, m.programName(program))
		if !isFile(candidate) {
			return nil, fmt.Errorf("%s was not found in %s", m.programName(program), folder)
		}
		programs[program] = candidate
	}
	return programs, nil
}

func (m *Manager) managed(spec Spec) (Found, bool) {
	var saved marker
	found, err := persist.Load(filepath.Join(m.folder(spec.ID), markerName), &saved)
	if err != nil || !found {
		return Found{}, false
	}
	out := Found{
		Where: FromApp, Folder: m.folder(spec.ID), Programs: map[string]string{}, Files: map[string]string{},
		Outdated: spec.Version != "" && saved.Version != spec.Version,
	}
	for _, name := range spec.Required {
		relative := saved.Files[name]
		if relative == "" || !filepath.IsLocal(relative) {
			return Found{}, false
		}
		full := filepath.Join(out.Folder, relative)
		if !isFile(full) {
			return Found{}, false
		}
		out.Files[name] = full
	}
	for _, program := range spec.Programs {
		if full := out.Files[m.programName(program)]; full != "" {
			out.Programs[program] = full
		}
	}
	return out, true
}

func (m *Manager) Locate(id string) Found {
	spec, ok := m.Spec(id)
	if !ok {
		return Found{}
	}
	m.mu.Lock()
	own := m.own[id]
	m.mu.Unlock()
	if own != "" {
		if programs, err := m.ownPrograms(spec, own); err == nil {
			return Found{Where: FromOwn, Folder: own, Programs: programs, Files: map[string]string{}}
		}
	}
	if found, ok := m.managed(spec); ok {
		return found
	}
	if len(spec.Programs) > 0 && spec.ID != Engine {
		programs := map[string]string{}
		for _, program := range spec.Programs {
			path, err := m.LookPath(program)
			if err != nil {
				return Found{}
			}
			programs[program] = path
		}
		return Found{Where: FromSystem, Folder: filepath.Dir(programs[spec.Programs[0]]), Programs: programs, Files: map[string]string{}}
	}
	return Found{}
}

func (m *Manager) Program(id, name string) string {
	return m.Locate(id).Programs[name]
}

func (m *Manager) ModelPath(id string) string {
	spec, ok := m.Spec(id)
	if !ok || len(spec.Required) == 0 {
		return ""
	}
	return m.Locate(id).Files[spec.Required[0]]
}

func (m *Manager) OwnPath(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.own[id]
}

func (m *Manager) saveOwn() error {
	return persist.Save(filepath.Join(m.Dir, ownName), m.own)
}

func (m *Manager) UseOwn(id, path string) error {
	spec, ok := m.Spec(id)
	if !ok {
		return refusal.New("there is no such package")
	}
	path = strings.TrimSpace(path)
	if !filepath.IsAbs(path) {
		return refusal.New("choose a file or folder on this computer")
	}
	if _, err := m.ownPrograms(spec, path); err != nil {
		return refusal.Errorf("%w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.own[id] = path
	return m.saveOwn()
}

func (m *Manager) ForgetOwn(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.own, id)
	return m.saveOwn()
}

func (m *Manager) claim(id string) (func(), error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.busy[id] {
		return nil, refusal.New("that package is already being changed")
	}
	m.busy[id] = true
	return func() {
		m.mu.Lock()
		delete(m.busy, id)
		m.mu.Unlock()
	}, nil
}

func (m *Manager) Remove(id string) error {
	if _, ok := m.Spec(id); !ok {
		return refusal.New("there is no such package")
	}
	release, err := m.claim(id)
	if err != nil {
		return err
	}
	defer release()
	folder := m.folder(id)
	if _, err := os.Stat(folder); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	doomed := folder + ".removing"
	_ = os.RemoveAll(doomed)
	if err := os.Rename(folder, doomed); err != nil {
		return refusal.New("the package is in use. Wait for the work using it to finish, then try again")
	}
	return os.RemoveAll(doomed)
}

func (m *Manager) DiskBytes(id string) int64 {
	total := int64(0)
	_ = filepath.WalkDir(m.folder(id), func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			if info, err := entry.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

func TotalBytes(spec Spec) int64 {
	total := int64(0)
	for _, file := range spec.Files {
		total += file.Bytes
	}
	return total
}

type counter struct {
	ctx    context.Context
	reader io.Reader
	done   *int64
	total  int64
	last   time.Time
	notify Progress
}

func (c *counter) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := c.reader.Read(p)
	*c.done += int64(n)
	if time.Since(c.last) >= 200*time.Millisecond || err != nil {
		c.last = time.Now()
		c.notify(PhaseDownloading, *c.done, c.total)
	}
	return n, err
}

func (m *Manager) download(ctx context.Context, file Download, target string, done *int64, total int64, notify Progress) error {
	address, err := url.Parse(file.URL)
	if err != nil {
		return err
	}
	if err := m.Validate(address); err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, file.URL, nil)
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", "PracticeMusic")
	client := *m.Client
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) > 5 {
			return errors.New("too many redirects")
		}
		return m.Validate(next.URL)
	}
	response, err := client.Do(request)
	if err != nil {
		var wrapped *url.Error
		if errors.As(err, &wrapped) {
			return fmt.Errorf("the download of %s did not start: %w", file.Name, wrapped.Err)
		}
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("the download of %s returned %s", file.Name, response.Status)
	}
	out, err := os.Create(target)
	if err != nil {
		return err
	}
	sum := sha256.New()
	body := &counter{ctx: ctx, reader: io.LimitReader(response.Body, file.Bytes+1), done: done, total: total, notify: notify}
	written, err := io.Copy(io.MultiWriter(out, sum), body)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("the download of %s stopped: %w", file.Name, err)
	}
	if written != file.Bytes || hex.EncodeToString(sum.Sum(nil)) != file.SHA256 {
		return fmt.Errorf("%s does not match its expected checksum, so nothing was installed", file.Name)
	}
	return nil
}

func hashFile(ctx context.Context, path string) (string, int64, error) {
	handle, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer handle.Close()
	sum := sha256.New()
	done := int64(0)
	size, err := io.Copy(sum, &counter{ctx: ctx, reader: handle, done: &done, notify: func(string, int64, int64) {}})
	return hex.EncodeToString(sum.Sum(nil)), size, err
}

func unzip(archive, target string, keep []string, budget *int64) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return fmt.Errorf("the archive cannot be opened: %w", err)
	}
	defer reader.Close()
	if len(reader.File) > maxZipEntries {
		return errors.New("the archive holds more files than expected")
	}
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		name := entry.Name[strings.LastIndexAny(entry.Name, `/\`)+1:]
		if len(keep) > 0 && !slices.Contains(keep, name) {
			continue
		}
		if !entry.Mode().IsRegular() || !filepath.IsLocal(name) {
			return fmt.Errorf("the archive holds something unexpected: %s", entry.Name)
		}
		source, err := entry.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(filepath.Join(target, name), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err != nil {
			source.Close()
			return err
		}
		written, err := io.Copy(out, io.LimitReader(source, *budget+1))
		source.Close()
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
		if *budget -= written; *budget < 0 {
			return errors.New("the archive unpacks to more than expected")
		}
	}
	return nil
}

func findFiles(root string, names []string) (map[string]string, error) {
	found := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		if slices.Contains(names, entry.Name()) && found[entry.Name()] == "" {
			relative, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			found[entry.Name()] = relative
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		if found[name] == "" {
			return nil, fmt.Errorf("%s was not in the download", name)
		}
	}
	return found, nil
}

func (m *Manager) assemble(ctx context.Context, spec Spec, sources []string, tree string) error {
	budget := maxUnpacked
	for i, source := range sources {
		switch spec.Layout {
		case LayoutSingle:
			if err := moveOrCopy(source, filepath.Join(tree, spec.Files[i].Name)); err != nil {
				return err
			}
		case LayoutInstaller:
			if err := m.Unpack(ctx, source, tree); err != nil {
				return err
			}
		case LayoutPick:
			if err := unzip(source, tree, spec.Keep, &budget); err != nil {
				return err
			}
		default:
			if err := unzip(source, tree, nil, &budget); err != nil {
				return err
			}
		}
	}
	return nil
}

func moveOrCopy(source, target string) error {
	if strings.HasSuffix(source, ".download") && os.Rename(source, target) == nil {
		return nil
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(target)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

func renameWhenFree(ctx context.Context, from, to string) error {
	var err error
	for range renameTries {
		if err = os.Rename(from, to); err == nil || !errors.Is(err, fs.ErrPermission) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(renamePause):
		}
	}
	return err
}

func (m *Manager) finish(ctx context.Context, spec Spec, tree string, notify Progress) error {
	files, err := findFiles(tree, spec.Required)
	if err != nil {
		return err
	}
	if len(spec.Probe) > 0 {
		notify(PhaseChecking, 0, 0)
		program := files[m.programName(spec.Probe[0])]
		if program == "" {
			return fmt.Errorf("%s was not in the download", spec.Probe[0])
		}
		if err := m.Probe(ctx, filepath.Join(tree, program), spec.Probe[1:]); err != nil {
			return fmt.Errorf("the program does not run on this computer: %w", err)
		}
	}
	if err := persist.Save(filepath.Join(tree, markerName), marker{Version: spec.Version, Files: files}); err != nil {
		return err
	}
	folder := m.folder(spec.ID)
	old := folder + ".old"
	_ = os.RemoveAll(old)
	had := false
	if _, err := os.Stat(folder); err == nil {
		if err := os.Rename(folder, old); err != nil {
			return refusal.New("the installed copy is in use. Wait for the work using it to finish, then try again")
		}
		had = true
	}
	if err := renameWhenFree(ctx, tree, folder); err != nil {
		if had {
			_ = os.Rename(old, folder)
		}
		return err
	}
	_ = os.RemoveAll(old)
	return nil
}

func (m *Manager) staging() (string, string, func(), error) {
	if err := os.MkdirAll(m.Dir, 0o755); err != nil {
		return "", "", nil, err
	}
	root, err := os.MkdirTemp(m.Dir, stagingPrefix)
	if err != nil {
		return "", "", nil, err
	}
	tree := filepath.Join(root, "t")
	if err := os.MkdirAll(tree, 0o755); err != nil {
		_ = os.RemoveAll(root)
		return "", "", nil, err
	}
	return root, tree, func() { _ = os.RemoveAll(root) }, nil
}

func (m *Manager) installable(id string) (Spec, error) {
	spec, ok := m.Spec(id)
	if !ok {
		return Spec{}, refusal.New("there is no such package")
	}
	if len(spec.Files) == 0 {
		return Spec{}, refusal.New("PracticeMusic cannot install this package on this computer")
	}
	return spec, nil
}

func (m *Manager) Install(ctx context.Context, id string, notify Progress) error {
	spec, err := m.installable(id)
	if err != nil {
		return err
	}
	release, err := m.claim(id)
	if err != nil {
		return err
	}
	defer release()
	root, tree, cleanup, err := m.staging()
	if err != nil {
		return err
	}
	defer cleanup()
	total, done := TotalBytes(spec), int64(0)
	sources := []string{}
	for i, file := range spec.Files {
		target := filepath.Join(root, fmt.Sprintf("%d.download", i))
		if spec.Layout == LayoutInstaller {
			target = filepath.Join(root, "i.msi")
		}
		notify(PhaseDownloading, done, total)
		if err := m.download(ctx, file, target, &done, total, notify); err != nil {
			return err
		}
		sources = append(sources, target)
	}
	notify(PhaseUnpacking, 0, 0)
	if err := m.assemble(ctx, spec, sources, tree); err != nil {
		return err
	}
	return m.finish(ctx, spec, tree, notify)
}

func (m *Manager) InstallFrom(ctx context.Context, id string, chosen []string, notify Progress) error {
	spec, err := m.installable(id)
	if err != nil {
		return err
	}
	release, err := m.claim(id)
	if err != nil {
		return err
	}
	defer release()
	matched := make([]string, len(spec.Files))
	for _, path := range chosen {
		notify(PhaseChecking, 0, 0)
		sum, _, err := hashFile(ctx, path)
		if err != nil {
			return refusal.Errorf("%s cannot be read", filepath.Base(path))
		}
		at := slices.IndexFunc(spec.Files, func(f Download) bool { return f.SHA256 == sum })
		if at < 0 {
			return refusal.Errorf("%s is not one of the files for %s, so nothing was installed", filepath.Base(path), spec.Name)
		}
		matched[at] = path
	}
	names := []string{}
	for i, path := range matched {
		if path == "" {
			names = append(names, spec.Files[i].Name)
		}
	}
	if len(names) > 0 {
		return refusal.Errorf("choose these files too: %s", strings.Join(names, ", "))
	}
	root, tree, cleanup, err := m.staging()
	if err != nil {
		return err
	}
	defer cleanup()
	if spec.Layout == LayoutInstaller {
		copied := filepath.Join(root, "i.msi")
		if err := moveOrCopy(matched[0], copied); err != nil {
			return err
		}
		matched[0] = copied
	}
	notify(PhaseUnpacking, 0, 0)
	if err := m.assemble(ctx, spec, matched, tree); err != nil {
		return err
	}
	return m.finish(ctx, spec, tree, notify)
}

func (m *Manager) ClearLeftovers() {
	found, err := filepath.Glob(filepath.Join(m.Dir, stagingPrefix+"*"))
	if err != nil {
		return
	}
	for _, path := range found {
		_ = os.RemoveAll(path)
	}
}

func Describe(spec Spec) string {
	names := []string{}
	for _, file := range spec.Files {
		host := ""
		if u, err := url.Parse(file.URL); err == nil {
			host = u.Hostname()
		}
		names = append(names, fmt.Sprintf("%s from %s", file.Name, host))
	}
	return strings.Join(names, ", ")
}
