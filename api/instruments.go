package api

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"sync"

	"github.com/kratejs/krate/packages/native/krate"

	"practice-music/api/engine"
	"practice-music/api/library"
	"practice-music/api/logger"
	"practice-music/api/refusal"
	"practice-music/api/stems"
)

type InstrumentJob struct {
	Running bool   `json:"running"`
	SongID  int64  `json:"songId"`
	Title   string `json:"title"`
	Stage   string `json:"stage"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
}

type SongInstruments struct {
	SongID  int64           `json:"songId"`
	Ready   bool            `json:"ready"`
	Loading bool            `json:"loading"`
	Active  bool            `json:"active"`
	Mix     []stems.Channel `json:"mix"`
}

type InstrumentState struct {
	ModelReady    bool            `json:"modelReady"`
	ModelBytes    int64           `json:"modelBytes"`
	Downloading   bool            `json:"downloading"`
	Downloaded    int64           `json:"downloaded"`
	ModelProblem  string          `json:"modelProblem"`
	Job           InstrumentJob   `json:"job"`
	Problem       string          `json:"problem"`
	ProblemSongID int64           `json:"problemSongId"`
	Song          SongInstruments `json:"song"`
}

type InstrumentModelInfo struct {
	Bytes   int64  `json:"bytes"`
	Source  string `json:"source"`
	Credit  string `json:"credit"`
	License string `json:"license"`
}

func emptyInstrumentState() InstrumentState {
	return InstrumentState{ModelBytes: stems.ModelBytes, Song: SongInstruments{Mix: stems.FlatMix()}}
}

var InstrumentStream = krate.NewSignal(emptyInstrumentState())

var (
	instrumentMu     sync.Mutex
	instrumentStatus = emptyInstrumentState()
	instrumentModel  *stems.Model
	instrumentCache  stems.Cache
	downloadStop     context.CancelFunc
	separationStop   context.CancelFunc
)

func publishInstruments() InstrumentState {
	next := instrumentStatus
	next.Song.Mix = slices.Clone(next.Song.Mix)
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

func loadInstruments(dir string) {
	model := stems.NewModel(filepath.Join(dir, "models"))
	model.OnProgress = func(done int64) {
		instrumentUpdate(func(s *InstrumentState) {
			if s.Downloading {
				s.Downloaded = done
			}
		})
	}
	cache := stems.Cache{Root: filepath.Join(dir, "stems"), Model: stems.ModelDigest}
	cache.Sweep()
	instrumentMu.Lock()
	defer instrumentMu.Unlock()
	instrumentModel, instrumentCache = model, cache
	instrumentStatus = emptyInstrumentState()
	instrumentStatus.ModelReady = model.Installed()
	publishInstruments()
}

func Instruments() InstrumentState {
	boot()
	instrumentMu.Lock()
	defer instrumentMu.Unlock()
	if instrumentModel != nil && !instrumentStatus.Downloading {
		instrumentStatus.ModelReady = instrumentModel.Installed()
	}
	return publishInstruments()
}

func InstrumentModel() InstrumentModelInfo {
	return InstrumentModelInfo{Bytes: stems.ModelBytes, Source: stems.ModelSource, Credit: stems.ModelCredit, License: stems.ModelLicense}
}

func DownloadInstrumentModel() error {
	boot()
	model, _ := instrumentParts()
	instrumentMu.Lock()
	defer instrumentMu.Unlock()
	if instrumentStatus.Downloading {
		return refusal.New("the model is already downloading")
	}
	if instrumentStatus.ModelReady {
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
			s.ModelReady = model.Installed()
		})
	}()
	return nil
}

func CancelInstrumentDownload() {
	boot()
	instrumentMu.Lock()
	defer instrumentMu.Unlock()
	if downloadStop != nil {
		downloadStop()
	}
}

func RemoveInstrumentModel() error {
	boot()
	model, _ := instrumentParts()
	instrumentMu.Lock()
	defer instrumentMu.Unlock()
	if instrumentStatus.Job.Running || instrumentStatus.Downloading {
		return refusal.New("wait for the current job to finish first")
	}
	if err := model.Remove(); err != nil {
		return err
	}
	instrumentStatus.ModelReady = model.Installed()
	publishInstruments()
	return nil
}

func SeparateSong(songID int64) error {
	boot()
	if lib == nil {
		return errLibrary()
	}
	song, err := lib.Get(songID)
	if err != nil {
		return err
	}
	source, err := stems.Describe(song.Path)
	if err != nil {
		return refusal.New("the song file could not be read")
	}
	separator, err := engine.ResolveDefault()
	if err != nil {
		return err
	}
	model, cache := instrumentParts()
	instrumentMu.Lock()
	defer instrumentMu.Unlock()
	if instrumentStatus.Job.Running {
		return refusal.New("another song is being separated")
	}
	if !instrumentStatus.ModelReady {
		return refusal.New("download the instrument model first")
	}
	ctx, cancel := context.WithCancel(context.Background())
	separationStop = cancel
	instrumentStatus.Job = InstrumentJob{Running: true, SongID: songID, Title: song.Title, Stage: stems.StageReading}
	instrumentStatus.Problem, instrumentStatus.ProblemSongID = "", 0
	publishInstruments()
	logger.Infof("separating %s", filepath.Base(song.Path))
	go separate(ctx, cancel, separator, model.Path(), cache, source, song)
	return nil
}

func separate(ctx context.Context, cancel context.CancelFunc, separator, model string, cache stems.Cache, source stems.Source, song library.Song) {
	defer cancel()
	cache.Discard(source.Path)
	command := engine.ToolCommand(ctx, separator, "separate", "--model", model, "--input", source.Path, "--out", cache.Working(source.Path), "--stop-with-parent", "yes")
	frames, err := stems.Run(ctx, command, func(p stems.Progress) {
		instrumentUpdate(func(s *InstrumentState) {
			s.Job.Stage, s.Job.Done, s.Job.Total = p.Stage, p.Done, p.Total
		})
	})
	if err == nil {
		err = cache.Commit(source, frames)
	}
	cancelled := errors.Is(err, context.Canceled)
	if err != nil {
		cache.Discard(source.Path)
	}
	instrumentUpdate(func(s *InstrumentState) {
		s.Job = InstrumentJob{}
		if err != nil && !cancelled {
			s.Problem, s.ProblemSongID = "Could not separate "+song.Title+": "+err.Error(), song.ID
		}
	})
	switch {
	case cancelled:
		logger.Infof("separation cancelled")
	case err != nil:
		logger.Warnf("separation failed: %v", err)
	default:
		logger.Infof("separated %s", filepath.Base(source.Path))
		if st := playerSnapshot(); st.Loaded && st.SongID == song.ID {
			attachInstruments(song.ID, source.Path)
		}
	}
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
	_, cache := instrumentParts()
	if cache.Root == "" {
		return
	}
	folder, ready := cache.Ready(path)
	mix := cache.Mix(path)
	if !claimInstruments(SongInstruments{SongID: songID, Ready: ready, Loading: ready, Mix: mix}) || !ready {
		return
	}
	ctx, cancel := engineCtx()
	defer cancel()
	err := playerControl(engine.PlayerControl{Stems: engineMix(mix)})
	if err == nil {
		err = sup.PlayerStems(ctx, folder, path)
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
	if instrumentStatus.Job.Running && instrumentStatus.Job.SongID == songID && separationStop != nil {
		separationStop()
	}
}

func detachInstruments() {
	instrumentUpdate(func(s *InstrumentState) { s.Song = SongInstruments{Mix: stems.FlatMix()} })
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
	if !st.Loaded || st.SongID != songID || song.SongID != songID || !song.Active {
		return nil
	}
	clean := stems.CleanMix(mix)
	if err := playerControl(engine.PlayerControl{Stems: engineMix(clean)}); err != nil {
		return err
	}
	instrumentUpdate(func(s *InstrumentState) {
		if s.Song.SongID == songID {
			s.Song.Mix = clean
		}
	})
	_, cache := instrumentParts()
	return cache.SaveMix(st.Path, clean)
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
		if err := sup.PlayerStems(ctx, "", st.Path); err != nil && !errors.Is(err, engine.ErrNotRunning) {
			return err
		}
	}
	forgetInstruments(song.Path)
	instrumentUpdate(func(s *InstrumentState) {
		if s.Song.SongID == songID {
			s.Song = SongInstruments{SongID: songID, Mix: stems.FlatMix()}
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
