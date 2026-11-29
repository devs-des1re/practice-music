package api

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kratejs/krate/packages/native/krate"

	"practice-music/api/engine"
	"practice-music/api/kit"
	"practice-music/api/logger"
	"practice-music/api/packages"
	"practice-music/api/refusal"
	"practice-music/api/stems"
	"practice-music/api/tools"
	"practice-music/api/update"
)

const (
	ytdlpPackage   = packages.YtDlp
	builtinPackage = "model-builtin"
	kitPackage     = "muldjordkit"
	webviewPackage = "webview"

	ytdlpSource       = "https://github.com/yt-dlp/yt-dlp"
	firstRuntimeYtdlp = "2025.11.12"
	versionTimeout    = 15 * time.Second
	publishPause      = 200 * time.Millisecond
)

type PackageInfo struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Purpose       string `json:"purpose"`
	Licence       string `json:"licence"`
	Source        string `json:"source"`
	Warning       string `json:"warning"`
	Hint          string `json:"hint"`
	Installed     bool   `json:"installed"`
	From          string `json:"from"`
	Outdated      bool   `json:"outdated"`
	Location      string `json:"location"`
	Version       string `json:"version"`
	DownloadBytes int64  `json:"downloadBytes"`
	DiskBytes     int64  `json:"diskBytes"`
	Downloads     string `json:"downloads"`
	FileCount     int    `json:"fileCount"`
	CanInstall    bool   `json:"canInstall"`
	CanFile       bool   `json:"canFile"`
	CanOwn        bool   `json:"canOwn"`
	OwnIsFolder   bool   `json:"ownIsFolder"`
	CanRemove     bool   `json:"canRemove"`
	Phase         string `json:"phase"`
	Done          int64  `json:"done"`
	Total         int64  `json:"total"`
	Error         string `json:"error"`
}

type FeatureInfo struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Needs   []string `json:"needs"`
	Missing []string `json:"missing"`
	Bytes   int64    `json:"bytes"`
	Ready   bool     `json:"ready"`
	Note    string   `json:"note"`
}

type PackageBoard struct {
	Items    []PackageInfo `json:"items"`
	Features []FeatureInfo `json:"features"`
	Folder   string        `json:"folder"`
}

var PackageStream = krate.NewSignal(PackageBoard{Items: []PackageInfo{}, Features: []FeatureInfo{}})

type packageJob struct {
	phase   string
	done    int64
	total   int64
	problem string
	cancel  context.CancelFunc
}

type packageFacts struct {
	found   packages.Found
	disk    int64
	version string
}

var (
	pkgMu      sync.Mutex
	pkgStore   *packages.Manager
	pkgJobs    = map[string]*packageJob{}
	pkgFacts   = map[string]packageFacts{}
	pkgPending bool
)

var featureList = []struct {
	id    string
	name  string
	needs []string
}{
	{"download", "Download songs", []string{packages.FFmpeg, ytdlpPackage, packages.Deno}},
	{"details", "Read song details and even out loudness", []string{packages.FFmpeg}},
	{"split-fast", "Split songs with the fast engine", []string{packages.Engine, packages.SixPart}},
	{"split-builtin", "Split songs with the built-in engine", []string{builtinPackage}},
	{"split-drums", "Split drums into kick, snare, toms and cymbals", []string{packages.Engine, packages.DrumSplit}},
	{"split-vocals", "Cleaner vocals", []string{packages.Engine, packages.Vocals}},
	{"kit", "Sampled drum kit", []string{kitPackage}},
	{"sheet", "Read pictures of sheet music", []string{packages.SheetReader}},
}

func loadPackages(dir string) {
	manager := packages.New(filepath.Join(dir, "packages"))
	manager.ClearLeftovers()
	pkgMu.Lock()
	defer pkgMu.Unlock()
	pkgStore = manager
}

func packageStore() *packages.Manager {
	pkgMu.Lock()
	defer pkgMu.Unlock()
	return pkgStore
}

func versionWord(line string) string {
	for _, word := range strings.Fields(line) {
		if word != "" && word[0] >= '0' && word[0] <= '9' {
			version, _, _ := strings.Cut(word, "-")
			return version
		}
	}
	return ""
}

func programVersion(id string, found packages.Found, spec packages.Spec) string {
	flag := ""
	switch id {
	case packages.FFmpeg:
		flag = "-version"
	case packages.Deno:
		flag = "--version"
	default:
		if found.Where == packages.FromApp {
			return spec.Version
		}
		return ""
	}
	if found.Where == packages.FromApp {
		return spec.Version
	}
	ctx, cancel := context.WithTimeout(context.Background(), versionTimeout)
	defer cancel()
	command := engine.ToolCommand(ctx, found.Programs[spec.Programs[0]], flag)
	output, err := command.Output()
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(string(output), "\n")
	return versionWord(line)
}

func factsFor(manager *packages.Manager, spec packages.Spec) packageFacts {
	pkgMu.Lock()
	cached, ok := pkgFacts[spec.ID]
	pkgMu.Unlock()
	if ok {
		return cached
	}
	next := packageFacts{found: manager.Locate(spec.ID)}
	if next.found.Where != packages.Missing {
		next.version = programVersion(spec.ID, next.found, spec)
	}
	next.disk = manager.DiskBytes(spec.ID)
	pkgMu.Lock()
	pkgFacts[spec.ID] = next
	pkgMu.Unlock()
	return next
}

func forgetPackageFacts() {
	pkgMu.Lock()
	defer pkgMu.Unlock()
	pkgFacts = map[string]packageFacts{}
}

func catalogItem(manager *packages.Manager, spec packages.Spec) PackageInfo {
	facts := factsFor(manager, spec)
	own := manager.OwnPath(spec.ID)
	item := PackageInfo{
		ID: spec.ID, Name: spec.Name, Purpose: spec.Purpose, Licence: spec.Licence, Source: spec.Source,
		Warning: spec.Warning, Hint: spec.Hint, Installed: facts.found.Where != packages.Missing,
		From: string(facts.found.Where), Outdated: facts.found.Outdated, Version: facts.version,
		DownloadBytes: packages.TotalBytes(spec), DiskBytes: facts.disk, Downloads: packages.Describe(spec),
		FileCount: len(spec.Files), CanInstall: len(spec.Files) > 0, CanFile: len(spec.Files) > 0,
		CanOwn: len(spec.Programs) > 0, OwnIsFolder: len(spec.Programs) > 1, CanRemove: facts.disk > 0,
	}
	switch facts.found.Where {
	case packages.FromApp:
		item.Location = facts.found.Folder
		item.CanInstall = item.CanInstall && facts.found.Outdated
	case packages.FromOwn:
		item.Location = own
	case packages.FromSystem:
		item.Location = facts.found.Folder
	}
	if own != "" && facts.found.Where != packages.FromOwn {
		item.Error = "Your chosen copy at " + own + " cannot be used any more."
		item.From = string(facts.found.Where)
	}
	return item
}

func ytdlpItem(manager *packages.Manager) PackageInfo {
	item := PackageInfo{
		ID: ytdlpPackage, Name: "yt-dlp", Purpose: "Downloads songs from video sites.", Licence: "Unlicense",
		Source: ytdlpSource, Downloads: "the newest release from github.com, checked against its published checksums",
		CanOwn: true,
	}
	if tm == nil {
		item.Error = "The downloader is not available."
		return item
	}
	status := tm.Status()
	if status.Source == "" {
		status.Path, status.Source = tm.Locate()
	}
	item.Installed = status.Source != tools.SourceMissing
	item.Location, item.Version = status.Path, status.Version
	switch status.Source {
	case tools.SourceManaged:
		item.From, item.CanRemove, item.Outdated = string(packages.FromApp), true, status.UpdateAvailable
	case tools.SourceOwn:
		item.From = string(packages.FromOwn)
	case tools.SourcePath:
		item.From = string(packages.FromSystem)
	}
	item.CanInstall = status.Source != tools.SourceOwn && (status.Source != tools.SourceManaged || status.UpdateAvailable)
	item.Error = status.Error
	if own := manager.OwnPath(ytdlpPackage); own != "" && status.Source != tools.SourceOwn {
		item.Error = "Your chosen copy at " + own + " cannot be used any more."
	}
	return item
}

func folderBytes(root string) int64 {
	total := int64(0)
	_ = filepath.WalkDir(root, func(_ string, entry os.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			if info, err := entry.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

func builtinItem() PackageInfo {
	instrumentMu.Lock()
	status, model := instrumentStatus, instrumentModel
	instrumentMu.Unlock()
	item := PackageInfo{
		ID: builtinPackage, Name: "Six instrument model (built-in engine)",
		Purpose: "Splits songs using only the processor, with the engine that comes with PracticeMusic.",
		Licence: stems.ModelLicense, Source: stems.ModelSource, Version: "1.0",
		Downloads: stems.ModelFile + " from huggingface.co", DownloadBytes: stems.ModelBytes, FileCount: 1,
		Installed: status.ModelReady, Error: status.ModelProblem,
	}
	if model != nil && status.ModelReady {
		item.From, item.Location, item.DiskBytes, item.CanRemove = string(packages.FromApp), model.Path(), stems.ModelBytes, true
	}
	item.CanInstall = !status.ModelReady
	if status.Downloading {
		item.Phase, item.Done, item.Total = packages.PhaseDownloading, status.Downloaded, stems.ModelBytes
		item.CanInstall = false
	}
	return item
}

func kitItem() PackageInfo {
	drumMu.Lock()
	state, installer := drumStatus.Kit, kitInstaller
	drumMu.Unlock()
	item := PackageInfo{
		ID: kitPackage, Name: kit.Name + " drum recordings",
		Purpose: "Real drum recordings for playing your e-kit through PracticeMusic.",
		Licence: kit.License, Source: kit.Source, Downloads: "a zip of the recordings from codeload.github.com",
		DownloadBytes: kit.ArchiveBytes, FileCount: 1, Installed: state.Installed, Error: state.Error,
		CanInstall: !state.Installed && state.Phase == "",
	}
	if installer != nil && state.Installed {
		item.From, item.Location, item.CanRemove = string(packages.FromApp), installer.Root(), state.Phase == ""
		item.DiskBytes, item.Version = kit.InstalledBytes, kit.Commit[:7]
	}
	if state.Phase != "" {
		item.Phase, item.Done, item.Total = state.Phase, state.Done, state.Total
	}
	return item
}

func webviewItem() PackageInfo {
	item := PackageInfo{
		ID: webviewPackage, Name: "Web view", Purpose: "Draws the PracticeMusic window.", From: string(packages.FromSystem),
		Installed: true,
	}
	switch runtime.GOOS {
	case "windows":
		item.Name, item.Licence = "Microsoft Edge WebView2 Runtime", "Microsoft software licence"
		item.Source = "https://developer.microsoft.com/microsoft-edge/webview2/"
		item.Version = packages.WebViewVersion()
		item.Hint = "Windows includes it, and the PracticeMusic installer adds it if it is missing."
	case "darwin":
		item.Name, item.Licence = "WebKit", "Part of macOS"
		item.Source, item.Hint = "https://webkit.org", "It is part of macOS."
	default:
		item.Name, item.Licence = "WebKitGTK 4.1", "LGPL"
		item.Source, item.Hint = "https://webkitgtk.org", "The deb and rpm packages ask your system to install it."
	}
	return item
}

func overlayJob(item PackageInfo) PackageInfo {
	pkgMu.Lock()
	defer pkgMu.Unlock()
	job := pkgJobs[item.ID]
	if job == nil {
		return item
	}
	if job.phase != "" {
		item.Phase, item.Done, item.Total = job.phase, job.done, job.total
		item.CanInstall, item.CanRemove = false, false
	}
	if job.problem != "" {
		item.Error = job.problem
	}
	return item
}

func buildFeatures(items []PackageInfo) []FeatureInfo {
	byID := map[string]PackageInfo{}
	for _, item := range items {
		byID[item.ID] = item
	}
	out := []FeatureInfo{}
	for _, feature := range featureList {
		next := FeatureInfo{ID: feature.id, Name: feature.name, Needs: slices.Clone(feature.needs), Missing: []string{}}
		for _, id := range feature.needs {
			item, ok := byID[id]
			if ok && item.Installed {
				continue
			}
			next.Missing = append(next.Missing, id)
			next.Bytes += item.DownloadBytes
			if ok && !item.CanInstall && item.Phase == "" && item.Hint != "" {
				next.Note = item.Name + ": " + item.Hint
			}
		}
		next.Ready = len(next.Missing) == 0
		out = append(out, next)
	}
	return out
}

func buildBoard() PackageBoard {
	manager := packageStore()
	if manager == nil {
		return PackageBoard{Items: []PackageInfo{}, Features: []FeatureInfo{}}
	}
	items := []PackageInfo{}
	for _, spec := range manager.Specs {
		if spec.ID == ytdlpPackage {
			items = append(items, ytdlpItem(manager))
			continue
		}
		items = append(items, catalogItem(manager, spec))
	}
	items = append(items, builtinItem(), kitItem(), webviewItem())
	for i := range items {
		items[i] = overlayJob(items[i])
	}
	return PackageBoard{Items: items, Features: buildFeatures(items), Folder: manager.Dir}
}

func publishPackages() PackageBoard {
	board := buildBoard()
	PackageStream.Set(board)
	return board
}

func touchPackages() {
	pkgMu.Lock()
	defer pkgMu.Unlock()
	if pkgPending || pkgStore == nil {
		return
	}
	pkgPending = true
	time.AfterFunc(publishPause, func() {
		pkgMu.Lock()
		pkgPending = false
		pkgMu.Unlock()
		publishPackages()
	})
}

func packagesChanged() {
	forgetPackageFacts()
	if tm != nil {
		ctx, cancel := context.WithTimeout(context.Background(), versionTimeout)
		defer cancel()
		tm.Refresh(ctx)
	}
	publishTools()
	refreshSeparationTools()
	publishPackages()
}

func separationBusy() bool {
	instrumentMu.Lock()
	defer instrumentMu.Unlock()
	return instrumentStatus.Job.Running
}

func refreshSeparationTools() {
	instrumentUpdate(func(s *InstrumentState) {
		if instrumentModel != nil && !s.Downloading {
			s.ModelReady = instrumentModel.Installed()
		}
	})
}

func chosenYtDlp() string {
	manager := packageStore()
	if manager == nil {
		return ""
	}
	found := manager.Locate(ytdlpPackage)
	if found.Where != packages.FromOwn {
		return ""
	}
	return found.Programs[ytdlpPackage]
}

func javascriptRuntime() string {
	manager := packageStore()
	if manager == nil || tm == nil {
		return ""
	}
	version := tm.Status().Version
	if version != "" && tools.CompareVersions(version, firstRuntimeYtdlp) < 0 {
		return ""
	}
	return manager.Program(packages.Deno, packages.Deno)
}

func PackageList() PackageBoard {
	boot()
	forgetPackageFacts()
	return publishPackages()
}

func startPackageJob(id string, work func(context.Context, packages.Progress) error) error {
	ctx, cancel := context.WithCancel(context.Background())
	pkgMu.Lock()
	if job := pkgJobs[id]; job != nil && job.phase != "" {
		pkgMu.Unlock()
		cancel()
		return refusal.New("that package is already being changed")
	}
	job := &packageJob{phase: packages.PhaseDownloading, cancel: cancel}
	pkgJobs[id] = job
	pkgMu.Unlock()
	publishPackages()
	go func() {
		defer cancel()
		last := time.Time{}
		err := work(ctx, func(phase string, done, total int64) {
			pkgMu.Lock()
			changed := job.phase != phase
			job.phase, job.done, job.total = phase, done, total
			pkgMu.Unlock()
			if changed || time.Since(last) >= publishPause {
				last = time.Now()
				publishPackages()
			}
		})
		pkgMu.Lock()
		job.phase = ""
		switch {
		case err == nil || ctx.Err() != nil:
			delete(pkgJobs, id)
		default:
			job.problem = "It was not installed: " + err.Error()
		}
		pkgMu.Unlock()
		switch {
		case ctx.Err() != nil:
			logger.Infof("installing %s was cancelled", id)
		case err != nil:
			logger.Warnf("installing %s failed: %v", id, err)
		default:
			logger.Infof("package %s installed", id)
		}
		packagesChanged()
	}()
	return nil
}

func PackageInstall(id string) error {
	boot()
	manager := packageStore()
	switch id {
	case builtinPackage:
		err := DownloadInstrumentModel()
		touchPackages()
		return err
	case kitPackage:
		err := DrumsKitDownload()
		touchPackages()
		return err
	case ytdlpPackage:
		if tm == nil {
			return refusal.New("the downloader is not available")
		}
		return startPackageJob(id, func(ctx context.Context, _ packages.Progress) error {
			_, err := tm.Install(ctx)
			return err
		})
	}
	if _, ok := manager.Spec(id); !ok {
		return refusal.New("there is no such package")
	}
	return startPackageJob(id, func(ctx context.Context, notify packages.Progress) error {
		return manager.Install(ctx, id, notify)
	})
}

func PackageInstallFrom(id string, files []string) error {
	boot()
	manager := packageStore()
	if _, ok := manager.Spec(id); !ok {
		return refusal.New("this package cannot be installed from a file")
	}
	chosen := slices.Clone(files)
	return startPackageJob(id, func(ctx context.Context, notify packages.Progress) error {
		return manager.InstallFrom(ctx, id, chosen, notify)
	})
}

func PackageCancel(id string) {
	boot()
	switch id {
	case builtinPackage:
		CancelInstrumentDownload()
	case kitPackage:
		DrumsKitCancel()
	default:
		pkgMu.Lock()
		defer pkgMu.Unlock()
		if job := pkgJobs[id]; job != nil && job.cancel != nil {
			job.cancel()
		}
	}
}

func PackageRemove(id string) error {
	boot()
	manager := packageStore()
	var err error
	switch id {
	case builtinPackage:
		err = RemoveInstrumentModel()
	case kitPackage:
		_, err = DrumsKitRemove()
	case ytdlpPackage:
		if tm != nil {
			err = tm.Remove()
		}
	default:
		if separationBusy() {
			return refusal.New("wait for the separation to finish first")
		}
		err = manager.Remove(id)
	}
	if err != nil {
		return err
	}
	pkgMu.Lock()
	delete(pkgJobs, id)
	pkgMu.Unlock()
	logger.Infof("package %s removed", id)
	packagesChanged()
	return nil
}

func PackageUseOwn(id, path string) error {
	boot()
	if err := packageStore().UseOwn(id, path); err != nil {
		return err
	}
	logger.Infof("package %s now uses a copy you chose", id)
	packagesChanged()
	return nil
}

func PackageForgetOwn(id string) error {
	boot()
	if err := packageStore().ForgetOwn(id); err != nil {
		return err
	}
	packagesChanged()
	return nil
}

func PackageOpenSource(id string) error {
	boot()
	for _, item := range buildBoard().Items {
		if item.ID == id && strings.HasPrefix(item.Source, "https://") {
			if err := update.Open(item.Source); err != nil {
				return refusal.Errorf("the page could not be opened: %w", err)
			}
			return nil
		}
	}
	return refusal.New("there is no page for that package")
}
