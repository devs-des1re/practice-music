package api

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kratejs/krate/packages/native/krate"

	"practice-music/api/cloud"
	"practice-music/api/engine"
	"practice-music/api/library"
	"practice-music/api/logger"
	"practice-music/api/packages"
	"practice-music/api/persist"
	"practice-music/api/refusal"
	"practice-music/api/separation"
	"practice-music/api/stems"
)

const partRate = 44_100

type InstrumentJob struct {
	Running bool        `json:"running"`
	SongID  int64       `json:"songId"`
	Title   string      `json:"title"`
	Stage   string      `json:"stage"`
	Done    int         `json:"done"`
	Total   int         `json:"total"`
	Percent float64     `json:"percent"`
	Ready   [][]float64 `json:"ready"`
	Engine  string      `json:"engine"`
	Backend string      `json:"backend"`
}

type SongInstruments struct {
	SongID    int64           `json:"songId"`
	Ready     bool            `json:"ready"`
	Loading   bool            `json:"loading"`
	Active    bool            `json:"active"`
	Partial   bool            `json:"partial"`
	Parts     []string        `json:"parts"`
	Mix       []stems.Channel `json:"mix"`
	HasKit    bool            `json:"hasKit"`
	HasVocals bool            `json:"hasVocals"`
}

type SeparationTools struct {
	Fast    bool `json:"fast"`
	Builtin bool `json:"builtin"`
	Drums   bool `json:"drums"`
	Vocals  bool `json:"vocals"`
	Cloud   bool `json:"cloud"`
}

type InstrumentState struct {
	ModelReady    bool                `json:"modelReady"`
	ModelBytes    int64               `json:"modelBytes"`
	Downloading   bool                `json:"downloading"`
	Downloaded    int64               `json:"downloaded"`
	ModelProblem  string              `json:"modelProblem"`
	Tools         SeparationTools     `json:"tools"`
	Options       separation.Options  `json:"options"`
	Job           InstrumentJob       `json:"job"`
	Queue         []separation.Queued `json:"queue"`
	QueuePaused   bool                `json:"queuePaused"`
	Problem       string              `json:"problem"`
	Notice        string              `json:"notice"`
	Notices       int                 `json:"notices"`
	ProblemSongID int64               `json:"problemSongId"`
	Finished      int                 `json:"finished"`
	FinishedTitle string              `json:"finishedTitle"`
	Song          SongInstruments     `json:"song"`
}

type SeparationEstimate struct {
	Known      bool    `json:"known"`
	Seconds    float64 `json:"seconds"`
	Engine     string  `json:"engine"`
	DrumsOnly  bool    `json:"drumsOnly"`
	Problem    string  `json:"problem"`
	SongID     int64   `json:"songId"`
	AlreadyHas bool    `json:"alreadyHas"`
	GPU        string  `json:"gpu"`
	Cost       float64 `json:"cost"`
}

type liveJob struct {
	item    separation.Queued
	path    string
	working string
	parts   []string
	ranges  separation.Ranges
	live    bool
}

type runResult struct {
	frames  int64
	parts   []string
	backend string
}

type separationRun struct {
	run    func(ctx context.Context, notify func(stems.Progress)) (runResult, error)
	item   separation.Queued
	cache  stems.Cache
	source stems.Source
	song   library.Song
	plan   separation.Plan
	before stems.Entry
}

func emptyJob() InstrumentJob {
	return InstrumentJob{Ready: [][]float64{}}
}

func emptySong(songID int64) SongInstruments {
	return SongInstruments{SongID: songID, Parts: []string{}, Mix: []stems.Channel{}}
}

func emptyInstrumentState() InstrumentState {
	return InstrumentState{
		ModelBytes: stems.ModelBytes, Options: separation.Clean(separation.Options{}),
		Job: emptyJob(), Queue: []separation.Queued{}, Song: emptySong(0),
	}
}

var InstrumentStream = krate.NewSignal(emptyInstrumentState())

var (
	instrumentMu     sync.Mutex
	instrumentStatus = emptyInstrumentState()
	instrumentModel  *stems.Model
	instrumentCache  stems.Cache
	downloadStop     context.CancelFunc
	separationStop   context.CancelFunc
	separationQueue  separation.Queue
	separationLive   *liveJob
	separationSpeeds *stems.Speeds
	queuePath        string
	optionsPath      string
)

func publishInstruments() InstrumentState {
	next := instrumentStatus
	next.Song.Mix = append([]stems.Channel{}, next.Song.Mix...)
	next.Song.Parts = append([]string{}, next.Song.Parts...)
	next.Queue = separationQueue.Snapshot()
	if next.Job.Ready == nil {
		next.Job.Ready = [][]float64{}
	}
	InstrumentStream.Set(next)
	return next
}

func instrumentUpdate(change func(*InstrumentState)) InstrumentState {
	instrumentMu.Lock()
	defer instrumentMu.Unlock()
	change(&instrumentStatus)
	touchPackages()
	return publishInstruments()
}

func instrumentParts() (*stems.Model, stems.Cache) {
	instrumentMu.Lock()
	defer instrumentMu.Unlock()
	return instrumentModel, instrumentCache
}

func separationTools() separation.Tools {
	tools := separation.Tools{BuiltinID: stems.ModelDigest, Cloud: cloudReady()}
	if model, _ := instrumentParts(); model != nil && model.Installed() {
		tools.BuiltinModel = model.Path()
	}
	manager := packageStore()
	if manager == nil {
		return tools
	}
	if program := manager.Program(packages.Engine, packages.SplitProgram); program != "" {
		tools.Runtime = filepath.Dir(program)
	}
	tools.SixModel = manager.ModelPath(packages.SixPart)
	tools.DrumModel = manager.ModelPath(packages.DrumSplit)
	tools.VocalModel = manager.ModelPath(packages.Vocals)
	return tools
}

func availableTools(tools separation.Tools) SeparationTools {
	return SeparationTools{
		Fast: tools.Fast(), Builtin: tools.Builtin(),
		Drums: tools.Fast() && tools.CanSplitDrums(), Vocals: tools.CanCleanVocals(), Cloud: tools.Cloud,
	}
}

func refreshSeparationTools() {
	tools := separationTools()
	instrumentUpdate(func(s *InstrumentState) {
		s.Tools = availableTools(tools)
		s.ModelReady = s.Tools.Fast || s.Tools.Builtin || s.Tools.Cloud
	})
}

func loadInstruments(dir string) {
	model := stems.NewModel(filepath.Join(dir, "models"))
	model.OnProgress = func(done int64) {
		instrumentUpdate(func(s *InstrumentState) {
			if s.Downloading {
				s.Downloaded = done
			}
		})
	}
	cache := stems.Cache{Root: filepath.Join(dir, "stems")}
	cache.Sweep()
	instrumentMu.Lock()
	instrumentModel, instrumentCache = model, cache
	separationSpeeds = stems.LoadSpeeds(filepath.Join(dir, "separation-speed.json"))
	queuePath = filepath.Join(dir, "separation-queue.json")
	optionsPath = filepath.Join(dir, "separation-options.json")
	separationQueue = separation.LoadQueue(queuePath)
	instrumentStatus = emptyInstrumentState()
	var options separation.Options
	if found, err := persist.Load(optionsPath, &options); err == nil && found {
		instrumentStatus.Options = separation.Clean(options)
	}
	instrumentStatus.QueuePaused = len(separationQueue.Items) > 0
	instrumentMu.Unlock()
	refreshSeparationTools()
}

func Instruments() InstrumentState {
	boot()
	refreshSeparationTools()
	instrumentMu.Lock()
	defer instrumentMu.Unlock()
	return publishInstruments()
}

func downloadInstrumentModel() error {
	boot()
	model, _ := instrumentParts()
	instrumentMu.Lock()
	defer instrumentMu.Unlock()
	if instrumentStatus.Downloading {
		return refusal.New("the model is already downloading")
	}
	if model.Installed() {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	downloadStop = cancel
	instrumentStatus.Downloading, instrumentStatus.Downloaded, instrumentStatus.ModelProblem = true, 0, ""
	publishInstruments()
	logger.Infof("downloading the instrument model")
	go func() {
		defer cancel()
		err := model.Install(ctx)
		problem := ""
		if err != nil && ctx.Err() == nil {
			problem = "The model was not installed: " + err.Error()
			logger.Warnf("%s", problem)
		}
		instrumentUpdate(func(s *InstrumentState) {
			s.Downloading, s.Downloaded, s.ModelProblem = false, 0, problem
		})
		packagesChanged()
	}()
	return nil
}

func cancelInstrumentDownload() {
	boot()
	instrumentMu.Lock()
	defer instrumentMu.Unlock()
	if downloadStop != nil {
		downloadStop()
	}
}

func removeInstrumentModel() error {
	boot()
	model, _ := instrumentParts()
	instrumentMu.Lock()
	busy := instrumentStatus.Job.Running || instrumentStatus.Downloading
	instrumentMu.Unlock()
	if busy {
		return refusal.New("wait for the current job to finish first")
	}
	if err := model.Remove(); err != nil {
		return err
	}
	refreshSeparationTools()
	return nil
}

func saveQueueLocked() {
	if queuePath == "" {
		return
	}
	var running *separation.Queued
	if separationLive != nil {
		item := separationLive.item
		running = &item
	}
	if err := separation.SaveQueue(queuePath, running, separationQueue); err != nil {
		logger.Warnf("the separation queue was not saved: %v", err)
	}
}

func SetSeparationOptions(options separation.Options) {
	boot()
	clean := separation.Clean(options)
	instrumentUpdate(func(s *InstrumentState) { s.Options = clean })
	if err := persist.Save(optionsPath, clean); err != nil {
		logger.Warnf("the separation choices were not saved: %v", err)
	}
}

func EstimateSeparation(songID int64, options separation.Options) SeparationEstimate {
	boot()
	out := SeparationEstimate{SongID: songID}
	if lib == nil {
		return out
	}
	song, err := lib.Get(songID)
	if err != nil {
		return out
	}
	_, cache := instrumentParts()
	entry, separated := cache.Entry(song.Path)
	if separated && separation.Satisfied(entry, separation.Clean(options)) {
		out.AlreadyHas = true
		return out
	}
	plan, err := separation.Choose(separationTools(), options, entry, separated)
	if err != nil {
		out.Problem = err.Error()
		return out
	}
	out.Engine, out.DrumsOnly = plan.Engine, plan.DrumsOnly
	instrumentMu.Lock()
	speeds := separationSpeeds
	instrumentMu.Unlock()
	if speeds != nil {
		out.Seconds, out.Known = speeds.Estimate(speedKey(plan), float64(song.DurationMs)/1000)
	}
	if plan.Engine == separation.EngineCloud {
		out.GPU, out.Cost = cloudEstimate(float64(song.DurationMs)/1000, out.Seconds, out.Known)
	}
	return out
}

func speedKey(plan separation.Plan) string {
	if plan.Engine == separation.EngineCloud {
		plan.Options.Device = separation.DeviceAuto
	}
	return stems.SpeedKey(plan.Engine, plan.Options.Device, plan.Options.Vocals, plan.Options.Drums, plan.DrumsOnly)
}

func QueueSeparation(songIDs []int64, options separation.Options) (int, error) {
	return queueSongs(songIDs, options, false)
}

func SeparateSong(songID int64, options separation.Options) error {
	_, err := queueSongs([]int64{songID}, options, true)
	return err
}

func queueSongs(songIDs []int64, options separation.Options, first bool) (int, error) {
	boot()
	if lib == nil {
		return 0, errLibrary()
	}
	options = separation.Clean(options)
	tools := separationTools()
	_, cache := instrumentParts()
	var refused error
	items := []separation.Queued{}
	for _, id := range songIDs {
		song, err := lib.Get(id)
		if err != nil {
			refused = err
			continue
		}
		entry, separated := cache.Entry(song.Path)
		if _, err := separation.Choose(tools, options, entry, separated); err != nil {
			refused = err
			continue
		}
		items = append(items, separation.Queued{SongID: song.ID, Title: song.Title, Options: options})
	}
	if first {
		slices.Reverse(items)
	}
	added := 0
	instrumentMu.Lock()
	for _, item := range items {
		if separationLive != nil && separationLive.item.SongID == item.SongID {
			continue
		}
		if separationQueue.Add(item, first) {
			added++
		}
	}
	if added > 0 {
		instrumentStatus.QueuePaused = false
		instrumentStatus.Problem, instrumentStatus.ProblemSongID = "", 0
	}
	saveQueueLocked()
	publishInstruments()
	instrumentMu.Unlock()
	if added == 0 && refused != nil {
		return 0, refused
	}
	startNextSeparation()
	return added, nil
}

func RemoveQueuedSeparation(songID int64) {
	boot()
	instrumentMu.Lock()
	defer instrumentMu.Unlock()
	separationQueue.Remove(songID)
	if len(separationQueue.Items) == 0 {
		instrumentStatus.QueuePaused = false
	}
	saveQueueLocked()
	publishInstruments()
}

func ClearSeparationQueue() {
	boot()
	instrumentMu.Lock()
	defer instrumentMu.Unlock()
	separationQueue = separation.Queue{}
	instrumentStatus.QueuePaused = false
	saveQueueLocked()
	publishInstruments()
}

func PauseSeparationQueue(paused bool) {
	boot()
	instrumentUpdate(func(s *InstrumentState) { s.QueuePaused = paused })
	if !paused {
		startNextSeparation()
	}
}

func playheadMs(songID int64) int64 {
	st := playerSnapshot()
	if !st.Loaded || st.SongID != songID {
		return 0
	}
	if st.Loop.Enabled && st.Loop.EndMs > st.Loop.StartMs {
		return int64(st.Loop.StartMs)
	}
	return int64(st.PositionMs)
}

func startNextSeparation() {
	if lib == nil {
		return
	}
	for {
		instrumentMu.Lock()
		if instrumentStatus.Job.Running || instrumentStatus.QueuePaused {
			instrumentMu.Unlock()
			return
		}
		item, ok := separationQueue.Next()
		if !ok {
			saveQueueLocked()
			publishInstruments()
			instrumentMu.Unlock()
			return
		}
		job := emptyJob()
		job.Running, job.SongID, job.Title, job.Stage = true, item.SongID, item.Title, stems.StageReading
		instrumentStatus.Job = job
		instrumentMu.Unlock()
		err := beginSeparation(item)
		if err == nil {
			return
		}
		logger.Warnf("separation did not start: %v", err)
		instrumentUpdate(func(s *InstrumentState) {
			s.Job = emptyJob()
			s.Problem, s.ProblemSongID = "Could not separate "+item.Title+": "+err.Error(), item.SongID
		})
	}
}

func cloudFallback(tools separation.Tools, item *separation.Queued, entry stems.Entry, separated bool, why error) (separation.Plan, string, error) {
	tools.Cloud = false
	item.Options = separation.Local(item.Options, tools)
	plan, err := separation.Choose(tools, item.Options, entry, separated)
	return plan, "Not using the cloud for " + item.Title + ": " + why.Error() + ". It is separating on this computer instead.", err
}

func cloudPlan(tools separation.Tools, item *separation.Queued, plan separation.Plan, entry stems.Entry, separated bool) (separation.Plan, cloud.Config, string, error) {
	if plan.Engine != separation.EngineCloud {
		return plan, cloud.Config{}, "", nil
	}
	cfg, err := cloudConfig()
	if err == nil && cloudOverLimit() {
		err = refusal.New("this month's cloud spending limit is reached")
	}
	if err == nil && cloudImageMissing() {
		err = refusal.New("the separator image could not be loaded on Modal earlier")
	}
	if err == nil {
		return plan, cfg, "", nil
	}
	plan, notice, err := cloudFallback(tools, item, entry, separated, err)
	return plan, cloud.Config{}, notice, err
}

func localRun(command *exec.Cmd) func(context.Context, func(stems.Progress)) (runResult, error) {
	return func(ctx context.Context, notify func(stems.Progress)) (runResult, error) {
		var out runResult
		frames, err := stems.Run(ctx, command, func(p stems.Progress) {
			if p.Backend != "" {
				out.backend = p.Backend
			}
			if p.Stage == stems.StageParts {
				out.parts = slices.Clone(p.Parts)
			}
			notify(p)
		})
		out.frames = frames
		return out, err
	}
}

func cloudRun(cfg cloud.Config, job cloud.Job) func(context.Context, func(stems.Progress)) (runResult, error) {
	return func(ctx context.Context, notify func(stems.Progress)) (runResult, error) {
		var prefetched sync.Once
		job.Notify = func(p stems.Progress) {
			if p.Stage == stems.StageParts {
				prefetched.Do(func() { go prefetchNextCloud() })
			}
			notify(p)
		}
		res, err := cloudRunner.Separate(ctx, cfg, job)
		return runResult{frames: res.Frames, parts: res.Parts, backend: res.Backend}, err
	}
}

func prefetchNextCloud() {
	instrumentMu.Lock()
	var next separation.Queued
	found := len(separationQueue.Items) > 0 && !instrumentStatus.QueuePaused
	if found {
		next = separationQueue.Items[0]
	}
	cache := instrumentCache
	instrumentMu.Unlock()
	if !found || lib == nil {
		return
	}
	song, err := lib.Get(next.SongID)
	if err != nil {
		return
	}
	entry, separated := cache.Entry(song.Path)
	plan, err := separation.Choose(separationTools(), next.Options, entry, separated)
	if err != nil || plan.Engine != separation.EngineCloud || plan.DrumsOnly {
		return
	}
	cloudRunner.Prefetch(song.Path)
}

func beginSeparation(item separation.Queued) error {
	song, err := lib.Get(item.SongID)
	if err != nil {
		return err
	}
	source, err := stems.Describe(song.Path)
	if err != nil {
		return refusal.New("the song file could not be read")
	}
	_, cache := instrumentParts()
	entry, separated := cache.Entry(song.Path)
	tools := separationTools()
	plan, err := separation.Choose(tools, item.Options, entry, separated)
	if err != nil {
		return err
	}
	plan, cfg, notice, err := cloudPlan(tools, &item, plan, entry, separated)
	if err != nil {
		return err
	}
	program := ""
	if plan.Engine != separation.EngineCloud {
		if program, err = engine.ResolveDefault(); err != nil {
			return err
		}
	}
	working := cache.Working(song.Path)
	run := separation.Run{Input: song.Path, Out: working, FirstMs: playheadMs(song.ID)}
	if plan.DrumsOnly {
		if err := cache.Seed(song.Path, entry.Parts); err != nil {
			return err
		}
		run.Input = stems.PartPath(entry.Folder, stems.DrumsPart)
	} else {
		cache.Discard(song.Path)
	}
	ctx, cancel := context.WithCancel(context.Background())
	live := &liveJob{item: item, path: song.Path, working: working, live: !separated}
	instrumentMu.Lock()
	separationStop, separationLive = cancel, live
	instrumentStatus.Job.Engine = plan.Engine
	if notice != "" {
		instrumentStatus.Notice, instrumentStatus.Notices = notice, instrumentStatus.Notices+1
	}
	saveQueueLocked()
	publishInstruments()
	instrumentMu.Unlock()
	if notice != "" {
		logger.Warnf("%s", notice)
	}
	logger.Infof("separating %s with the %s engine", filepath.Base(song.Path), plan.Engine)
	work := separationRun{item: item, cache: cache, source: source, song: song, plan: plan, before: entry}
	if plan.Engine == separation.EngineCloud {
		work.run = cloudRun(cfg, cloud.Job{Input: run.Input, Plan: plan, FirstMs: run.FirstMs, Working: working})
	} else {
		work.run = localRun(engine.ToolCommand(ctx, program, separation.Arguments(tools, plan, run)...))
	}
	go separate(ctx, cancel, work, live)
	return nil
}

func rangesInSeconds(ranges separation.Ranges) [][]float64 {
	out := [][]float64{}
	for _, span := range ranges {
		out = append(out, []float64{float64(span[0]) / partRate, float64(span[1]) / partRate})
	}
	return out
}

func noteProgress(live *liveJob, p stems.Progress) {
	attach := false
	var fresh [][2]int64
	instrumentUpdate(func(s *InstrumentState) {
		if separationLive != live {
			return
		}
		s.Job.Stage, s.Job.Done, s.Job.Total, s.Job.Percent = p.Stage, p.Done, p.Total, p.Percent
		if p.Percent == 0 && p.Total > 0 {
			s.Job.Percent = float64(p.Done) / float64(p.Total) * 100
		}
		if p.Stage == stems.StageParts {
			live.parts = slices.Clone(p.Parts)
			s.Job.Stage, s.Job.Backend = stems.StagePreparing, p.Backend
			attach = live.live
		}
		if len(p.Ready) == 2 {
			live.ranges = live.ranges.Add(p.Ready[0], p.Ready[1])
			s.Job.Ready = rangesInSeconds(live.ranges)
			fresh = [][2]int64{{p.Ready[0], p.Ready[1]}}
		}
	})
	if attach {
		attachLive(live)
	} else if fresh != nil && live.live && !lastStretch(p) {
		sendReady(live, fresh)
	}
}

func lastStretch(p stems.Progress) bool {
	return p.Total > 0 && p.Done >= p.Total
}

func showingPartial(songID int64) bool {
	song := InstrumentStream.Get().Song
	return song.SongID == songID && song.Partial
}

func attachLive(live *liveJob) {
	instrumentMu.Lock()
	parts, ranges := slices.Clone(live.parts), slices.Clone(live.ranges)
	cache := instrumentCache
	instrumentMu.Unlock()
	st := playerSnapshot()
	if !st.Loaded || st.SongID != live.item.SongID || !stems.ValidParts(parts) {
		return
	}
	playable := stems.Playable(parts)
	mix := cache.Mix(live.path, playable)
	next := SongInstruments{
		SongID: st.SongID, Loading: true, Partial: true, Parts: playable, Mix: mix,
		HasKit: stems.HasKit(parts), HasVocals: live.item.Options.Vocals,
	}
	if !claimInstruments(next) {
		return
	}
	ctx, cancel := engineCtx()
	defer cancel()
	err := playerControl(engine.PlayerControl{Stems: engineMix(mix)})
	if err == nil {
		err = sup.PlayerStems(ctx, live.working, st.Path, playable, true)
	}
	if err != nil {
		finishInstruments(st.SongID, err.Error())
		return
	}
	if len(ranges) > 0 {
		sendReady(live, ranges)
	}
}

func sendReady(live *liveJob, ranges [][2]int64) {
	if !showingPartial(live.item.SongID) {
		return
	}
	ctx, cancel := engineCtx()
	defer cancel()
	if err := sup.PlayerStemsReady(ctx, live.working, live.path, ranges); err != nil && !errors.Is(err, engine.ErrNotRunning) {
		logger.Warnf("a finished section was not sent to the player: %v", err)
	}
}

func retryLocally(work separationRun, why error) bool {
	if work.plan.Engine != separation.EngineCloud {
		return false
	}
	tools := separationTools()
	tools.Cloud = false
	item := work.item
	item.Options = separation.Local(item.Options, tools)
	notice := "The cloud could not separate " + work.song.Title + ": " + why.Error() + ". It is separating on this computer instead."
	instrumentMu.Lock()
	added := separationQueue.Add(item, true)
	if added {
		instrumentStatus.Notice, instrumentStatus.Notices = notice, instrumentStatus.Notices+1
	}
	instrumentMu.Unlock()
	if added {
		logger.Warnf("%s", notice)
	}
	return added
}

func cloudQueueEmpty() bool {
	instrumentMu.Lock()
	defer instrumentMu.Unlock()
	return len(separationQueue.Items) == 0 || instrumentStatus.QueuePaused
}

func separate(ctx context.Context, cancel context.CancelFunc, work separationRun, live *liveJob) {
	defer cancel()
	started := time.Now()
	res, err := work.run(ctx, func(p stems.Progress) { noteProgress(live, p) })
	made := res.parts
	if err == nil {
		if work.plan.DrumsOnly {
			made = separation.MergedParts(work.before.Parts, made)
		}
		err = work.cache.Commit(work.source, res.frames, made, work.plan.Model)
	}
	cancelled := errors.Is(err, context.Canceled)
	if err != nil {
		work.cache.Discard(work.source.Path)
	}
	if err != nil && !cancelled && work.plan.Engine == separation.EngineCloud {
		noteCloudFailure(err)
	}
	retried := err != nil && !cancelled && retryLocally(work, err)
	instrumentUpdate(func(s *InstrumentState) {
		s.Job = emptyJob()
		if separationLive == live {
			separationLive = nil
		}
		if err != nil && !cancelled && !retried {
			s.Problem, s.ProblemSongID = "Could not separate "+work.song.Title+": "+err.Error(), work.song.ID
		}
		if err == nil {
			s.Finished, s.FinishedTitle = s.Finished+1, work.song.Title
		}
		saveQueueLocked()
	})
	switch {
	case cancelled:
		logger.Infof("separation cancelled")
	case err != nil:
		logger.Warnf("separation failed: %v", err)
	default:
		finishSpeed(work, time.Since(started).Seconds(), float64(res.frames)/partRate, res.backend)
	}
	if work.plan.Engine == separation.EngineCloud {
		if err == nil {
			noteCloudSong()
		}
		if cancelled && cloudQueueEmpty() {
			cloudRunner.Close()
		}
	}
	loaded := playerSnapshot()
	if loaded.Loaded && loaded.SongID == work.song.ID {
		if err != nil {
			dropPartial(work.song.ID, loaded.Path)
		} else {
			attachInstruments(work.song.ID, work.source.Path)
		}
	}
	startNextSeparation()
}

func finishSpeed(work separationRun, took, songSeconds float64, backend string) {
	if strings.TrimSpace(backend) == "" {
		backend = "an unknown device"
	}
	logger.Infof("separated %s in %.0f s on %s", filepath.Base(work.source.Path), took, backend)
	instrumentMu.Lock()
	speeds := separationSpeeds
	instrumentMu.Unlock()
	if speeds == nil {
		return
	}
	if err := speeds.Note(speedKey(work.plan), took, songSeconds); err != nil {
		logger.Warnf("the separation speed was not saved: %v", err)
	}
}

func dropPartial(songID int64, path string) {
	if !showingPartial(songID) {
		return
	}
	ctx, cancel := engineCtx()
	defer cancel()
	if err := sup.PlayerStems(ctx, "", path, nil, false); err != nil && !errors.Is(err, engine.ErrNotRunning) {
		logger.Warnf("the unfinished instruments were not removed from the player: %v", err)
	}
	instrumentUpdate(func(s *InstrumentState) {
		if s.Song.SongID == songID {
			s.Song = emptySong(songID)
		}
	})
}

func CancelSeparation() {
	boot()
	instrumentMu.Lock()
	defer instrumentMu.Unlock()
	if separationStop != nil {
		separationStop()
	}
}

func attachInstruments(songID int64, path string) {
	instrumentMu.Lock()
	cache, live := instrumentCache, separationLive
	instrumentMu.Unlock()
	if cache.Root == "" {
		return
	}
	entry, ready := cache.Entry(path)
	if !ready {
		if claimInstruments(emptySong(songID)) && live != nil && live.item.SongID == songID && live.live {
			attachLive(live)
		}
		return
	}
	playable := stems.Playable(entry.Parts)
	mix := cache.Mix(path, playable)
	next := SongInstruments{
		SongID: songID, Ready: true, Loading: true, Parts: playable, Mix: mix,
		HasKit: stems.HasKit(entry.Parts), HasVocals: strings.HasSuffix(entry.Model, "+vocals"),
	}
	if !claimInstruments(next) {
		return
	}
	ctx, cancel := engineCtx()
	defer cancel()
	err := playerControl(engine.PlayerControl{Stems: engineMix(mix)})
	if err == nil {
		err = sup.PlayerStems(ctx, entry.Folder, path, playable, false)
	}
	if err != nil {
		finishInstruments(songID, err.Error())
	}
}

func finishInstruments(songID int64, problem string) {
	instrumentUpdate(func(s *InstrumentState) {
		if s.Song.SongID != songID || !s.Song.Loading {
			return
		}
		s.Song.Loading, s.Song.Active = false, problem == ""
		if problem != "" {
			s.Problem, s.ProblemSongID = "The instruments could not be loaded: "+problem, songID
		}
	})
	if problem != "" {
		logger.Warnf("instruments were not loaded: %s", problem)
	}
}

func handleStemsFrame(frame engine.StemsFrame) {
	st := playerSnapshot()
	if !st.Loaded || st.Path != frame.Path {
		return
	}
	problem := frame.Error
	if problem == "" && !frame.Active {
		problem = "the engine did not use them"
	}
	finishInstruments(st.SongID, problem)
}

func claimInstruments(next SongInstruments) bool {
	instrumentMu.Lock()
	defer instrumentMu.Unlock()
	if st := playerSnapshot(); !st.Loaded || st.SongID != next.SongID {
		return false
	}
	instrumentStatus.Song = next
	if instrumentStatus.ProblemSongID == next.SongID && next.Ready {
		instrumentStatus.Problem, instrumentStatus.ProblemSongID = "", 0
	}
	publishInstruments()
	return true
}

func cancelSeparationOf(songID int64) {
	instrumentMu.Lock()
	defer instrumentMu.Unlock()
	separationQueue.Remove(songID)
	if instrumentStatus.Job.Running && instrumentStatus.Job.SongID == songID && separationStop != nil {
		separationStop()
	}
}

func detachInstruments() {
	instrumentUpdate(func(s *InstrumentState) { s.Song = emptySong(0) })
}

func engineMix(mix []stems.Channel) []engine.StemChannel {
	out := make([]engine.StemChannel, len(mix))
	for i, c := range mix {
		out[i] = engine.StemChannel{DB: c.DB, Mute: c.Mute, Solo: c.Solo}
	}
	return out
}

func SetInstrumentMix(songID int64, mix []stems.Channel) error {
	boot()
	st := playerSnapshot()
	song := InstrumentStream.Get().Song
	if !st.Loaded || st.SongID != songID || song.SongID != songID || !song.Active || len(mix) != len(song.Parts) {
		return nil
	}
	clean := stems.CleanMix(mix, len(song.Parts))
	if err := playerControl(engine.PlayerControl{Stems: engineMix(clean)}); err != nil {
		return err
	}
	instrumentUpdate(func(s *InstrumentState) {
		if s.Song.SongID == songID {
			s.Song.Mix = clean
		}
	})
	_, cache := instrumentParts()
	return cache.SaveMix(st.Path, song.Parts, clean)
}

func RemoveInstruments(songID int64) error {
	boot()
	if lib == nil {
		return errLibrary()
	}
	song, err := lib.Get(songID)
	if err != nil {
		return err
	}
	if job := InstrumentStream.Get().Job; job.Running && job.SongID == songID {
		return refusal.New("cancel the separation first")
	}
	if st := playerSnapshot(); st.Loaded && st.SongID == songID {
		ctx, cancel := engineCtx()
		defer cancel()
		if err := sup.PlayerStems(ctx, "", st.Path, nil, false); err != nil && !errors.Is(err, engine.ErrNotRunning) {
			return err
		}
	}
	forgetInstruments(song.Path)
	instrumentUpdate(func(s *InstrumentState) {
		if s.Song.SongID == songID {
			s.Song = emptySong(songID)
		}
	})
	return nil
}

func forgetInstruments(path string) {
	_, cache := instrumentParts()
	if cache.Root == "" {
		return
	}
	if err := cache.Remove(path); err != nil {
		logger.Warnf("separated instruments were not removed: %v", err)
	}
}
