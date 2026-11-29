package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kratejs/krate/packages/native/krate"

	"practice-music/api/engine"
	"practice-music/api/library"
	"practice-music/api/logger"
	"practice-music/api/metronome"
	"practice-music/api/persist"
	"practice-music/api/refusal"
	"practice-music/api/trainer"
	"practice-music/api/trash"
)

const (
	drillTick      = 80 * time.Millisecond
	drillGraceMs   = 150.0
	drillJumpBeats = 1.0
	drillPassLead  = 0.5

	drillLargeOffsetMs = 120.0
	drillRecentKept    = 64
	drillHistoryKept   = 200
	drillSettle        = 90 * time.Millisecond
	drillLostAfter     = 3 * time.Second
	maxImportBytes     = 24 << 20

	drillTiming  = "timing"
	drillChart   = "chart"
	drillMeasure = "calibrating"

	drillMetronome = "metronome"
	drillSong      = "song"

	phaseIdle    = "idle"
	phaseWaiting = "waiting"
	phaseRunning = "running"
	phasePaused  = "paused"
	phaseDone    = "done"
)

var chartID = regexp.MustCompile(`^[0-9a-f]{16}$`)

type TrainerSetup struct {
	Mode         string   `json:"mode"`
	ChartID      string   `json:"chartId"`
	Source       string   `json:"source"`
	Subdivision  int      `json:"subdivision"`
	Level        string   `json:"level"`
	SpeedPercent float64  `json:"speedPercent"`
	FromBar      int      `json:"fromBar"`
	ToBar        int      `json:"toBar"`
	SongBar      int      `json:"songBar"`
	Loop         bool     `json:"loop"`
	SpeedUp      bool     `json:"speedUp"`
	SpeedStep    float64  `json:"speedStep"`
	SpeedTarget  float64  `json:"speedTarget"`
	SpeedNeed    float64  `json:"speedNeed"`
	SkipLanes    []string `json:"skipLanes"`
}

type TrainerRecord struct {
	At           int64   `json:"at"`
	Mode         string  `json:"mode"`
	Name         string  `json:"name"`
	Level        string  `json:"level"`
	SpeedPercent float64 `json:"speedPercent"`
	Accuracy     float64 `json:"accuracy"`
	OnTime       int     `json:"onTime"`
	Early        int     `json:"early"`
	Late         int     `json:"late"`
	Missed       int     `json:"missed"`
	Extra        int     `json:"extra"`
	MeanMs       float64 `json:"meanMs"`
}

type trainerFile struct {
	OffsetMs     float64         `json:"offsetMs"`
	CalibratedAt int64           `json:"calibratedAt"`
	Setup        TrainerSetup    `json:"setup"`
	History      []TrainerRecord `json:"history"`
}

type ChartInfo struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Source string  `json:"source"`
	Bpm    float64 `json:"bpm"`
	Bars   int     `json:"bars"`
	Notes  int     `json:"notes"`
}

type TrainerDocument struct {
	Setup        TrainerSetup    `json:"setup"`
	OffsetMs     float64         `json:"offsetMs"`
	CalibratedAt int64           `json:"calibratedAt"`
	Charts       []ChartInfo     `json:"charts"`
	History      []TrainerRecord `json:"history"`
	Lanes        []trainer.Lane  `json:"lanes"`
	SheetReader  bool            `json:"sheetReader"`
}

type TrainerState struct {
	Phase        string              `json:"phase"`
	Mode         string              `json:"mode"`
	Status       string              `json:"status"`
	Problem      string              `json:"problem"`
	ChartID      string              `json:"chartId"`
	Name         string              `json:"name"`
	Source       string              `json:"source"`
	PlayBeat     float64             `json:"playBeat"`
	MsPerBeat    float64             `json:"msPerBeat"`
	Start        float64             `json:"start"`
	Length       float64             `json:"length"`
	Loop         bool                `json:"loop"`
	Pass         int                 `json:"pass"`
	LastPass     float64             `json:"lastPass"`
	SpeedPercent float64             `json:"speedPercent"`
	Subdivision  int                 `json:"subdivision"`
	GoodMs       float64             `json:"goodMs"`
	MatchMs      float64             `json:"matchMs"`
	Stats        trainer.Stats       `json:"stats"`
	Recent       []trainer.Judgement `json:"recent"`
	Collected    int                 `json:"collected"`
	Needed       int                 `json:"needed"`
	OffsetMs     float64             `json:"offsetMs"`
	Revision     int                 `json:"revision"`
}

func idleTrainer() TrainerState {
	return TrainerState{Phase: phaseIdle, Stats: trainer.EmptyStats(), Recent: []trainer.Judgement{}}
}

var TrainerStream = krate.NewSignal(idleTrainer())

type drillSession struct {
	setup   TrainerSetup
	state   TrainerState
	scorer  *trainer.Scorer
	tally   *trainer.Tally
	passes  map[int]*trainer.Tally
	passed  int
	windows trainer.Windows

	countIn   float64
	originMs  float64
	beatMs    float64
	grid      library.Grid
	baseLoops int64
	haveBase  bool
	waiting   bool

	lastBeat    float64
	lastAt      time.Time
	haveLast    bool
	interrupted bool
	heardAt     time.Time

	measured map[int]float64
	speed    float64
	stop     chan struct{}
	restore  func()
}

var drill struct {
	sync.Mutex
	loaded   bool
	path     string
	folder   string
	file     trainerFile
	session  *drillSession
	shown    TrainerState
	revision int
	starting sync.Mutex
}

func defaultTrainerSetup() TrainerSetup {
	return TrainerSetup{
		Mode: drillTiming, Source: drillMetronome, Subdivision: 2, Level: trainer.LevelNormal,
		SpeedPercent: 100, SongBar: 1, Loop: true, SpeedStep: 5, SpeedTarget: 100, SpeedNeed: 90, SkipLanes: []string{},
	}
}

func between(v, low, high, fallback float64) float64 {
	if math.IsNaN(v) || v == 0 {
		return fallback
	}
	return min(high, max(low, v))
}

func cleanSetup(in TrainerSetup) TrainerSetup {
	def := defaultTrainerSetup()
	if in.Mode != drillChart {
		in.Mode = drillTiming
	}
	if in.Source != drillSong {
		in.Source = drillMetronome
	}
	in.Subdivision = min(8, max(1, in.Subdivision))
	if !slices.Contains([]string{trainer.LevelRelaxed, trainer.LevelNormal, trainer.LevelStrict}, in.Level) {
		in.Level = def.Level
	}
	if !chartID.MatchString(in.ChartID) {
		in.ChartID = ""
	}
	in.SpeedPercent = between(in.SpeedPercent, 25, 200, def.SpeedPercent)
	in.SpeedStep = between(in.SpeedStep, 1, 25, def.SpeedStep)
	in.SpeedTarget = between(in.SpeedTarget, 25, 200, def.SpeedTarget)
	in.SpeedNeed = between(in.SpeedNeed, 1, 100, def.SpeedNeed)
	in.FromBar = min(trainer.MaxBars, max(0, in.FromBar))
	in.ToBar = min(trainer.MaxBars, max(0, in.ToBar))
	in.SongBar = min(100000, max(-1000, in.SongBar))
	if in.SkipLanes == nil {
		in.SkipLanes = []string{}
	}
	return in
}

func loadTrainerLocked() {
	if drill.loaded {
		return
	}
	drill.loaded = true
	drill.path = filepath.Join(configDir(), "trainer.json")
	drill.folder = filepath.Join(configDir(), "charts")
	drill.file = trainerFile{Setup: defaultTrainerSetup(), History: []TrainerRecord{}}
	var stored trainerFile
	found, err := persist.Load(drill.path, &stored)
	switch {
	case err != nil:
		logger.Warnf("trainer settings were not loaded: %v", err)
	case found:
		stored.Setup = cleanSetup(stored.Setup)
		if stored.History == nil {
			stored.History = []TrainerRecord{}
		}
		drill.file = stored
	}
	drill.shown = idleTrainer()
	drill.shown.OffsetMs = drill.file.OffsetMs
}

func saveTrainerLocked() {
	if err := persist.Save(drill.path, drill.file); err != nil {
		logger.Warnf("trainer settings were not saved: %v", err)
	}
}

func publishTrainerLocked() {
	state := drill.shown
	if s := drill.session; s != nil {
		state = s.state
		if s.tally != nil {
			state.Stats = s.tally.Stats()
		}
		state.Recent = slices.Clone(s.state.Recent)
		drill.shown = state
	}
	state.OffsetMs = drill.file.OffsetMs
	state.Revision = drill.revision
	TrainerStream.Set(state)
}

func chartPath(id string) (string, error) {
	if !chartID.MatchString(id) {
		return "", refusal.New("that chart does not exist")
	}
	drill.Lock()
	defer drill.Unlock()
	loadTrainerLocked()
	return filepath.Join(drill.folder, id+".json"), nil
}

func readChartByID(id string) (trainer.Chart, error) {
	var chart trainer.Chart
	path, err := chartPath(id)
	if err != nil {
		return chart, err
	}
	found, err := persist.Load(path, &chart)
	if err != nil || !found {
		return chart, refusal.New("that chart could not be opened")
	}
	chart.ID = id
	return chart, chart.Normalize()
}

func allCharts() []trainer.Chart {
	drill.Lock()
	loadTrainerLocked()
	folder := drill.folder
	drill.Unlock()
	entries, err := os.ReadDir(folder)
	if err != nil {
		return []trainer.Chart{}
	}
	out := []trainer.Chart{}
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok || !chartID.MatchString(id) {
			continue
		}
		if chart, err := readChartByID(id); err == nil {
			out = append(out, chart)
		}
	}
	slices.SortStableFunc(out, func(a, b trainer.Chart) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}

func newChartID() (string, error) {
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

func storeChart(chart trainer.Chart) (trainer.Chart, error) {
	if err := chart.Normalize(); err != nil {
		return chart, err
	}
	if !chartID.MatchString(chart.ID) {
		id, err := newChartID()
		if err != nil {
			return chart, err
		}
		chart.ID = id
	}
	path, err := chartPath(chart.ID)
	if err != nil {
		return chart, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return chart, err
	}
	if err := persist.Save(path, chart); err != nil {
		return chart, err
	}
	drill.Lock()
	drill.revision++
	publishTrainerLocked()
	drill.Unlock()
	return chart, nil
}

func chartInfo(chart trainer.Chart) ChartInfo {
	return ChartInfo{
		ID: chart.ID, Name: chart.Name, Source: chart.Source, Bpm: chart.Bpm,
		Bars: len(chart.Bars), Notes: len(chart.Notes),
	}
}

func TrainerGet() TrainerDocument {
	boot()
	charts := []ChartInfo{}
	for _, chart := range allCharts() {
		charts = append(charts, chartInfo(chart))
	}
	reader := sheetReaderPath() != ""
	drill.Lock()
	defer drill.Unlock()
	loadTrainerLocked()
	publishTrainerLocked()
	return TrainerDocument{
		Setup: drill.file.Setup, OffsetMs: drill.file.OffsetMs, CalibratedAt: drill.file.CalibratedAt,
		Charts: charts, History: slices.Clone(drill.file.History), Lanes: trainer.Lanes(), SheetReader: reader,
	}
}

func TrainerSetSetup(setup TrainerSetup) TrainerSetup {
	boot()
	drill.Lock()
	defer drill.Unlock()
	loadTrainerLocked()
	drill.file.Setup = cleanSetup(setup)
	saveTrainerLocked()
	return drill.file.Setup
}

func TrainerSetOffset(ms float64) float64 {
	boot()
	drill.Lock()
	defer drill.Unlock()
	loadTrainerLocked()
	if math.IsNaN(ms) {
		ms = 0
	}
	drill.file.OffsetMs = math.Round(min(300, max(-300, ms)))
	drill.file.CalibratedAt = 0
	saveTrainerLocked()
	publishTrainerLocked()
	return drill.file.OffsetMs
}

func TrainerClearHistory() {
	boot()
	drill.Lock()
	defer drill.Unlock()
	loadTrainerLocked()
	drill.file.History = []TrainerRecord{}
	drill.revision++
	saveTrainerLocked()
	publishTrainerLocked()
}

func TrainerHistory() []TrainerRecord {
	boot()
	drill.Lock()
	defer drill.Unlock()
	loadTrainerLocked()
	return slices.Clone(drill.file.History)
}

func TrainerCharts() []ChartInfo {
	boot()
	out := []ChartInfo{}
	for _, chart := range allCharts() {
		out = append(out, chartInfo(chart))
	}
	return out
}

func TrainerChart(id string) (trainer.Chart, error) {
	boot()
	return readChartByID(id)
}

func TrainerSaveChart(chart trainer.Chart) (trainer.Chart, error) {
	boot()
	return storeChart(chart)
}

func TrainerDeleteChart(id string) error {
	boot()
	if drillUses(id) {
		return refusal.New("stop practising this chart before you delete it")
	}
	path, err := chartPath(id)
	if err != nil {
		return err
	}
	if err := trash.Move(path); err != nil {
		return err
	}
	drill.Lock()
	drill.revision++
	publishTrainerLocked()
	drill.Unlock()
	return nil
}

func drillUses(id string) bool {
	drill.Lock()
	defer drill.Unlock()
	return drill.session != nil && drill.session.state.ChartID == id
}

func parseChartFile(path string) (trainer.Chart, error) {
	var chart trainer.Chart
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return chart, refusal.New("that file cannot be opened")
	}
	if info.Size() > maxImportBytes {
		return chart, refusal.New("that file is too large to be a drum chart")
	}
	handle, err := os.Open(path)
	if err != nil {
		return chart, refusal.New("that file cannot be opened")
	}
	defer handle.Close()
	data, err := io.ReadAll(io.LimitReader(handle, maxImportBytes))
	if err != nil {
		return chart, refusal.New("that file could not be read")
	}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mid", ".midi":
		return trainer.ParseMIDI(data, name)
	case ".musicxml", ".xml", ".mxl":
		return trainer.ParseMusicXML(data, name)
	default:
		return chart, refusal.New("choose a MIDI or MusicXML file")
	}
}

func TrainerImportChart(path string) (trainer.Chart, error) {
	boot()
	chart, err := parseChartFile(strings.TrimSpace(path))
	if err != nil {
		return chart, err
	}
	saved, err := storeChart(chart)
	if err == nil {
		logger.Infof("imported a drum chart with %d bars and %d notes", len(saved.Bars), len(saved.Notes))
	}
	return saved, err
}

func chartsForBackup() []trainer.Chart { return allCharts() }

func restoreCharts(charts []trainer.Chart) int {
	restored := 0
	for _, chart := range charts {
		if _, err := storeChart(chart); err == nil {
			restored++
		}
	}
	return restored
}

func engineTimeline() (engine.Timing, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return sup.Timeline(ctx)
}

func (s *drillSession) position(t engine.Timing) (float64, float64, bool) {
	switch {
	case s.state.Mode == drillMeasure:
		if t.Click == nil {
			return 0, 0, false
		}
		if s.waiting && t.Click.Beat > trainer.CalibrationCountIn {
			return 0, 0, false
		}
		s.waiting = false
		return t.Click.Beat, t.Click.MsPerBeat, true
	case s.state.Mode == drillTiming:
		if t.Song != nil && s.grid.Bpm > 0 && t.Song.Speed > 0 {
			beat := 60000 / s.grid.Bpm
			return (t.Song.Ms - s.grid.OffsetMs - float64(s.grid.Downbeat)*beat) / beat, beat / t.Song.Speed, true
		}
		if t.Click != nil {
			return t.Click.Beat, t.Click.MsPerBeat, true
		}
	case s.state.Source == drillSong:
		if t.Song == nil || t.Song.Speed <= 0 || s.beatMs <= 0 {
			return 0, 0, false
		}
		inPass := (t.Song.Ms-s.originMs)/s.beatMs - s.state.Start
		if s.waiting {
			if inPass < -2 || inPass > 2 {
				return 0, 0, false
			}
			s.waiting = false
		}
		if !s.haveBase {
			s.baseLoops, s.haveBase = t.Song.Loops, true
		}
		pass := int64(0)
		if s.state.Loop {
			pass = max(0, t.Song.Loops-s.baseLoops)
		}
		return float64(pass)*s.state.Length + inPass, s.beatMs / t.Song.Speed, true
	default:
		if t.Click == nil {
			return 0, 0, false
		}
		if s.waiting {
			if t.Click.Beat > s.countIn {
				return 0, 0, false
			}
			s.waiting = false
		}
		return t.Click.Beat - s.countIn, t.Click.MsPerBeat, true
	}
	return 0, 0, false
}

func (s *drillSession) note(j trainer.Judgement) {
	s.tally.Add(j)
	if s.state.Loop {
		pass := s.passes[j.Pass]
		if pass == nil {
			pass = trainer.NewTally(s.windows)
			s.passes[j.Pass] = pass
		}
		pass.Add(j)
	}
	s.state.Recent = append(s.state.Recent, j)
	if len(s.state.Recent) > drillRecentKept {
		s.state.Recent = slices.Clone(s.state.Recent[len(s.state.Recent)-drillRecentKept:])
	}
}

func (s *drillSession) finishPasses(judged float64) (float64, bool) {
	changed := false
	for s.state.Loop && s.passed < s.scorer.CompletedPasses() &&
		judged >= float64(s.passed+1)*s.state.Length-drillPassLead {
		if found := s.passes[s.passed]; found != nil {
			accuracy := found.Stats().Total.Accuracy
			s.state.LastPass = accuracy
			if s.setup.SpeedUp && accuracy >= s.setup.SpeedNeed && s.speed < s.setup.SpeedTarget {
				s.speed = min(s.setup.SpeedTarget, s.speed+s.setup.SpeedStep)
				changed = true
			}
			delete(s.passes, s.passed)
		}
		s.passed++
	}
	return s.speed, changed
}

func trainerHit(pad string, timing engine.Timing) {
	drill.Lock()
	defer drill.Unlock()
	s := drill.session
	if s == nil {
		return
	}
	position, msPerBeat, ok := s.position(timing)
	if !ok || msPerBeat <= 0 {
		return
	}
	if s.state.Mode == drillMeasure {
		if beat, offset, ok := trainer.CalibrationOffset(position, msPerBeat); ok {
			if _, seen := s.measured[beat]; !seen {
				s.measured[beat] = offset
				s.state.Collected = len(s.measured)
				publishTrainerLocked()
			}
		}
		return
	}
	adjusted := position - drill.file.OffsetMs/msPerBeat
	if j, ok := s.scorer.Hit(trainer.LaneForPad(pad), adjusted, msPerBeat); ok {
		s.note(j)
		publishTrainerLocked()
	}
}

func drillActive() bool {
	drill.Lock()
	defer drill.Unlock()
	return drill.session != nil
}

func trainerTestPad(pad string) {
	if !drillActive() {
		return
	}
	timing, err := engineTimeline()
	if err != nil {
		logger.Warnf("the test hit was not timed: %v", err)
		return
	}
	trainerHit(pad, timing)
}

func TrainerTestHit(pad string) {
	boot()
	trainerTestPad(pad)
}

func (s *drillSession) tickLocked(timing engine.Timing, now time.Time) (apply func(), finish string) {
	position, msPerBeat, ok := s.position(timing)
	if !ok {
		s.interrupted = s.haveLast
		switch {
		case s.waiting:
			s.state.Phase = phaseWaiting
		case now.Sub(s.heardAt) > drillLostAfter || s.state.Source == drillSong:
			s.state.Phase = phasePaused
		}
		return nil, ""
	}
	s.heardAt = now
	s.state.Phase = phaseRunning
	s.state.PlayBeat, s.state.MsPerBeat = position, msPerBeat
	if s.state.Mode == drillMeasure {
		s.state.Phase = drillMeasure
		if position >= trainer.CalibrationCountIn+trainer.CalibrationBeats+0.6 {
			return nil, "calibrated"
		}
		return nil, ""
	}
	if s.state.Mode == drillTiming {
		return nil, ""
	}
	if s.haveLast {
		expected := s.lastBeat
		if !s.interrupted {
			expected += float64(now.Sub(s.lastAt).Microseconds()) / 1000 / msPerBeat
		}
		if math.Abs(position-expected) > drillJumpBeats {
			s.scorer.Jump(position)
			s.passed = s.scorer.CompletedPasses()
			clear(s.passes)
		}
	}
	s.lastBeat, s.lastAt, s.haveLast, s.interrupted = position, now, true, false
	judged := position - (drill.file.OffsetMs+drillGraceMs)/msPerBeat
	for _, j := range s.scorer.Advance(judged, msPerBeat) {
		s.note(j)
	}
	if s.state.Loop && s.state.Length > 0 {
		s.state.Pass = max(0, int(math.Floor(position/s.state.Length)))
	}
	if speed, changed := s.finishPasses(judged); changed {
		s.state.SpeedPercent = speed
		s.state.Status = "Well played. The speed is now " + trimNumber(speed) + "%."
		source := s.state.Source
		bpm := s.beatTempo()
		apply = func() { setDrillSpeed(source, bpm, speed) }
	}
	if s.scorer.Done(judged, msPerBeat) {
		finish = "Finished the chart."
	}
	return apply, finish
}

func (s *drillSession) beatTempo() float64 {
	if s.beatMs <= 0 {
		return 0
	}
	return 60000 / s.beatMs
}

func trimNumber(v float64) string {
	data, err := json.Marshal(math.Round(v*10) / 10)
	if err != nil {
		return ""
	}
	return string(data)
}

func drillTempo(bpm, speedPercent float64) float64 {
	return math.Round(min(metronome.MaxBpm, max(metronome.MinBpm, bpm*speedPercent/100))*100) / 100
}

func setDrillSpeed(source string, bpm, speedPercent float64) {
	var err error
	if source == drillSong {
		err = applySpeed(speedPercent / 100)
	} else {
		setup := GetMetronome()
		setup.Bpm = drillTempo(bpm, speedPercent)
		_, err = SetMetronomeState(setup)
	}
	if err != nil {
		logger.Warnf("the practice speed was not changed: %v", err)
	}
}

func runDrill(s *drillSession) {
	ticker := time.NewTicker(drillTick)
	defer ticker.Stop()
	failures := 0
	for {
		select {
		case <-s.stop:
			return
		case <-ticker.C:
		}
		timing, err := engineTimeline()
		drill.Lock()
		if drill.session != s {
			drill.Unlock()
			return
		}
		if err != nil {
			failures++
			if failures > 20 {
				drill.Unlock()
				go endDrill(s, "The audio engine stopped answering, so practice ended.", true)
				return
			}
			drill.Unlock()
			continue
		}
		failures = 0
		apply, finish := s.tickLocked(timing, time.Now())
		publishTrainerLocked()
		drill.Unlock()
		if apply != nil {
			apply()
		}
		if finish != "" {
			endDrill(s, finish, true)
			return
		}
	}
}

func (s *drillSession) recordLocked(now time.Time) (TrainerRecord, bool) {
	if s.tally == nil {
		return TrainerRecord{}, false
	}
	total := s.tally.Stats().Total
	if total.Hits == 0 {
		return TrainerRecord{}, false
	}
	return TrainerRecord{
		At: now.UnixMilli(), Mode: s.state.Mode, Name: s.state.Name, Level: s.setup.Level,
		SpeedPercent: s.state.SpeedPercent, Accuracy: total.Accuracy, OnTime: total.OnTime, Early: total.Early,
		Late: total.Late, Missed: total.Missed, Extra: total.Extra, MeanMs: total.MeanMs,
	}, true
}

func calibrationResultLocked(s *drillSession) string {
	offsets := []float64{}
	for _, offset := range s.measured {
		offsets = append(offsets, offset)
	}
	slices.Sort(offsets)
	result, err := trainer.Calibrate(offsets)
	if err != nil {
		return "Calibration did not finish: " + err.Error() + "."
	}
	drill.file.OffsetMs = result.OffsetMs
	drill.file.CalibratedAt = time.Now().UnixMilli()
	saveTrainerLocked()
	message := "Calibrated to " + trimNumber(result.OffsetMs) + " ms, from " + trimNumber(float64(result.Used)) +
		" hits that varied by about " + trimNumber(result.SpreadMs) + " ms."
	if math.Abs(result.OffsetMs) > drillLargeOffsetMs {
		message += " That is a large delay. Wireless headphones can cause it. If yours are wired, check that you hit with the clicks and try again."
	}
	return message
}

func endDrill(s *drillSession, message string, keep bool) {
	drill.Lock()
	if s == nil || drill.session != s {
		drill.Unlock()
		return
	}
	close(s.stop)
	if message == "calibrated" {
		message = calibrationResultLocked(s)
	}
	if record, ok := s.recordLocked(time.Now()); ok && keep {
		drill.file.History = append(drill.file.History, record)
		if len(drill.file.History) > drillHistoryKept {
			drill.file.History = slices.Clone(drill.file.History[len(drill.file.History)-drillHistoryKept:])
		}
		drill.revision++
		saveTrainerLocked()
	}
	publishTrainerLocked()
	drill.session = nil
	drill.shown.Phase = phaseDone
	drill.shown.Status = message
	publishTrainerLocked()
	restore := s.restore
	drill.Unlock()
	if restore != nil {
		restore()
	}
}

func currentDrill() *drillSession {
	drill.Lock()
	defer drill.Unlock()
	return drill.session
}

func TrainerStop() {
	boot()
	drill.starting.Lock()
	defer drill.starting.Unlock()
	endDrill(currentDrill(), "Practice stopped.", true)
}

func newDrill(setup TrainerSetup, mode, name string) *drillSession {
	windows := trainer.WindowsFor(setup.Level)
	state := idleTrainer()
	state.Phase, state.Mode, state.Name = phaseWaiting, mode, name
	state.GoodMs, state.MatchMs = windows.GoodMs, windows.MatchMs
	state.SpeedPercent, state.Subdivision = setup.SpeedPercent, setup.Subdivision
	return &drillSession{
		setup: setup, state: state, windows: windows, speed: setup.SpeedPercent,
		passes: map[int]*trainer.Tally{}, measured: map[int]float64{}, stop: make(chan struct{}), heardAt: time.Now(),
	}
}

func beginDrill(s *drillSession) {
	drill.Lock()
	loadTrainerLocked()
	drill.session = s
	publishTrainerLocked()
	drill.Unlock()
	go runDrill(s)
}

func keepMetronome() func() {
	before := GetMetronome()
	wasRunning := metronomeRunning()
	return func() {
		if _, err := stopMetronome(); err != nil {
			logger.Warnf("the metronome was not stopped: %v", err)
		}
		if _, err := SetMetronomeState(before); err != nil {
			logger.Warnf("the metronome settings were not restored: %v", err)
		}
		if wasRunning {
			if _, err := startMetronome(); err != nil {
				logger.Warnf("the metronome did not start again: %v", err)
			}
		}
	}
}

func restartMetronome(bpm float64, beatsPerBar int) error {
	if playerSnapshot().Playing {
		if err := PlayerPause(); err != nil {
			return err
		}
	}
	if _, err := stopMetronome(); err != nil {
		return err
	}
	setup := GetMetronome()
	setup.Bpm, setup.BeatsPerBar = bpm, beatsPerBar
	if _, err := SetMetronomeState(setup); err != nil {
		return err
	}
	time.Sleep(drillSettle)
	_, err := startMetronome()
	return err
}

func startTiming(setup TrainerSetup) error {
	s := newDrill(setup, drillTiming, "Timing practice")
	s.scorer = trainer.NewTimingScorer(setup.Subdivision, s.windows)
	s.tally = trainer.NewTally(s.windows)
	if st := playerSnapshot(); st.Loaded {
		s.grid = st.Grid
	}
	s.state.Status = "Play along to the click, or to a song that has a beat grid."
	if !metronomeRunning() && !playerSnapshot().Playing {
		restore := keepMetronome()
		if _, err := startMetronome(); err != nil {
			return err
		}
		s.restore = restore
	}
	beginDrill(s)
	return nil
}

func startChartWithMetronome(setup TrainerSetup, chart trainer.Chart) error {
	s := newDrill(setup, drillChart, chart.Name)
	start, end, from, _ := chart.Region(setup.FromBar, setup.ToBar)
	perBar := min(metronome.MaxBeats, max(1, int(math.Round(chart.Bars[from-1].Beats))))
	s.state.ChartID, s.state.Source, s.state.Loop = chart.ID, drillMetronome, setup.Loop
	s.state.Start, s.state.Length = start, end-start
	s.countIn = float64(perBar)
	s.beatMs = 60000 / chart.Bpm
	s.scorer = trainer.NewChartScorer(chart, start, end, setup.Loop, setup.SkipLanes, s.windows)
	if s.scorer.Count() == 0 {
		return refusal.New("there are no notes to play in those bars")
	}
	s.tally = trainer.NewTally(s.windows)
	s.waiting = true
	s.state.PlayBeat = -s.countIn
	s.state.Status = "One bar of clicks, then play."
	tempo := drillTempo(chart.Bpm, setup.SpeedPercent)
	s.state.MsPerBeat = 60000 / tempo
	restore := keepMetronome()
	if err := restartMetronome(tempo, perBar); err != nil {
		restore()
		return err
	}
	s.restore = restore
	beginDrill(s)
	return nil
}

func startChartWithSong(setup TrainerSetup, chart trainer.Chart) error {
	st, err := requireSong()
	if err != nil {
		return err
	}
	first, ok := barStartMs(st.Grid, setup.SongBar)
	if !ok {
		return refusal.New("this song has no beat grid yet. Set it under the Beat grid tab first")
	}
	s := newDrill(setup, drillChart, chart.Name+" with "+st.Title)
	start, end, _, _ := chart.Region(setup.FromBar, setup.ToBar)
	beat := 60000 / st.Grid.Bpm
	fromMs, toMs := first+start*beat, first+end*beat
	if fromMs >= st.DurationMs || toMs <= 0 {
		return refusal.New("those bars fall outside the song. Change the song bar where the chart starts")
	}
	s.state.ChartID, s.state.Source, s.state.Loop = chart.ID, drillSong, setup.Loop
	s.state.Start, s.state.Length = start, end-start
	s.originMs, s.beatMs, s.grid = first, beat, st.Grid
	s.scorer = trainer.NewChartScorer(chart, start, end, setup.Loop, setup.SkipLanes, s.windows)
	if s.scorer.Count() == 0 {
		return refusal.New("there are no notes to play in those bars")
	}
	s.tally = trainer.NewTally(s.windows)
	s.waiting = true
	s.state.MsPerBeat = beat * 100 / setup.SpeedPercent
	s.state.Status = "The chart follows the song."
	restore := keepSong(st)
	steps := []func() error{
		PlayerPause,
		func() error {
			if st.CountIn > 0 {
				return nil
			}
			return PlayerSetCountIn(max(1, st.Grid.BeatsPerBar))
		},
		func() error { return applySpeed(setup.SpeedPercent / 100) },
		func() error {
			if setup.Loop {
				return PlayerSetLoop(max(0, fromMs), min(st.DurationMs, toMs), true)
			}
			if st.Loop.Enabled {
				return PlayerSetLoop(st.Loop.StartMs, st.Loop.EndMs, false)
			}
			return nil
		},
		func() error { return PlayerSeek(max(0, fromMs)) },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			restore()
			return err
		}
	}
	s.restore = restore
	beginDrill(s)
	if err := PlayerPlay(); err != nil {
		endDrill(s, "The song did not start.", false)
		return err
	}
	return nil
}

func keepSong(before PlayerState) func() {
	return func() {
		now := playerSnapshot()
		if !now.Loaded || now.SongID != before.SongID {
			return
		}
		steps := []func() error{
			PlayerPause,
			func() error { return applySpeed(before.Speed) },
			func() error { return PlayerSetCountIn(before.CountIn) },
			func() error {
				if before.Loop.EndMs > before.Loop.StartMs {
					return PlayerSetLoop(before.Loop.StartMs, before.Loop.EndMs, before.Loop.Enabled)
				}
				current := playerSnapshot().Loop
				if current.Enabled {
					return PlayerSetLoop(current.StartMs, current.EndMs, false)
				}
				return nil
			},
		}
		for _, step := range steps {
			if err := step(); err != nil {
				logger.Warnf("the song was not put back as it was: %v", err)
			}
		}
	}
}

func TrainerStart(setup TrainerSetup) error {
	boot()
	drill.starting.Lock()
	defer drill.starting.Unlock()
	endDrill(currentDrill(), "Practice stopped.", true)
	setup = TrainerSetSetup(setup)
	if err := ensureAudio(); err != nil {
		return err
	}
	if setup.Mode == drillTiming {
		return startTiming(setup)
	}
	chart, err := readChartByID(setup.ChartID)
	if err != nil {
		return refusal.New("choose a chart to practise")
	}
	if setup.Source == drillSong {
		return startChartWithSong(setup, chart)
	}
	return startChartWithMetronome(setup, chart)
}

func TrainerCalibrate() error {
	boot()
	drill.starting.Lock()
	defer drill.starting.Unlock()
	endDrill(currentDrill(), "Practice stopped.", true)
	if err := ensureAudio(); err != nil {
		return err
	}
	drill.Lock()
	loadTrainerLocked()
	setup := drill.file.Setup
	drill.Unlock()
	s := newDrill(setup, drillMeasure, "Calibration")
	s.waiting = true
	s.state.Needed = trainer.CalibrationBeats
	s.state.Status = "Listen to four clicks, then hit one pad on each of the next sixteen."
	restore := keepMetronome()
	if err := restartMetronome(trainer.CalibrationBpm, 4); err != nil {
		restore()
		return err
	}
	s.restore = restore
	beginDrill(s)
	return nil
}

func trainerTransport(name string) {
	if name != "end" {
		return
	}
	s := currentDrill()
	if s == nil {
		return
	}
	drill.Lock()
	finishes := s.state.Source == drillSong && !s.state.Loop
	drill.Unlock()
	if finishes {
		go endDrill(s, "The song ended.", true)
	}
}

func trainerSwitch(on bool) error {
	if !on {
		TrainerStop()
		return nil
	}
	drill.Lock()
	loadTrainerLocked()
	setup := drill.file.Setup
	drill.Unlock()
	return TrainerStart(setup)
}

func trainerAccuracy() float64 {
	drill.Lock()
	defer drill.Unlock()
	loadTrainerLocked()
	if s := drill.session; s != nil && s.tally != nil {
		return s.tally.Stats().Total.Accuracy
	}
	if n := len(drill.file.History); n > 0 {
		return drill.file.History[n-1].Accuracy
	}
	return 0
}
