package api

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"practice-music/api/engine"
	"practice-music/api/trainer"
)

func practiceChart(t *testing.T) trainer.Chart {
	t.Helper()
	chart := trainer.Chart{
		Name: "two bars", Source: trainer.SourceGrid, Bpm: 120, Bars: trainer.EvenBars(2, 4, 4),
		Notes: []trainer.Note{{Beat: 0, Lane: trainer.LaneKick}, {Beat: 4, Lane: trainer.LaneSnare}},
	}
	if err := chart.Normalize(); err != nil {
		t.Fatal(err)
	}
	return chart
}

func useSession(t *testing.T, s *drillSession, offset float64) {
	t.Helper()
	drill.Lock()
	drill.loaded, drill.session = true, s
	drill.file = trainerFile{OffsetMs: offset, Setup: defaultTrainerSetup(), History: []TrainerRecord{}}
	drill.Unlock()
	t.Cleanup(func() {
		drill.Lock()
		drill.loaded, drill.session, drill.file = false, nil, trainerFile{}
		drill.Unlock()
	})
}

func clickAt(beat float64) engine.Timing {
	return engine.Timing{Click: &engine.ClickTime{Beat: beat, MsPerBeat: 500, BeatsPerBar: 4}}
}

func chartSession(t *testing.T, source string, loop bool) *drillSession {
	t.Helper()
	chart := practiceChart(t)
	setup := defaultTrainerSetup()
	s := newDrill(setup, drillChart, chart.Name)
	s.state.Source, s.state.Loop, s.state.Length = source, loop, 8
	s.scorer = trainer.NewChartScorer(chart, 0, 8, loop, nil, s.windows)
	s.tally = trainer.NewTally(s.windows)
	s.countIn, s.beatMs, s.waiting = 4, 500, true
	return s
}

func TestHitsWaitForTheFreshClickAndTakeTheCalibrationOff(t *testing.T) {
	s := chartSession(t, drillMetronome, false)
	useSession(t, s, 20)
	trainerHit("kick", clickAt(97.04))
	trainerHit("kick", clickAt(0.5))
	trainerHit("kick", clickAt(4.04))
	trainerHit("snare", clickAt(8.14))
	trainerHit("a pad of my own", clickAt(8.2))
	total := s.tally.Stats().Total
	if total.Hits != 2 || total.OnTime != 1 || total.Late != 1 {
		t.Fatalf("%+v %+v", total, s.state.Recent)
	}
	if first := s.state.Recent[0]; first.OffsetMs != 0 || first.Result != trainer.OnTime {
		t.Fatalf("%+v", first)
	}
}

func TestASongLoopCountsPassesAndSpeedsUpAfterAGoodOne(t *testing.T) {
	s := chartSession(t, drillSong, true)
	s.setup.SpeedUp, s.setup.SpeedNeed, s.setup.SpeedStep, s.setup.SpeedTarget = true, 90, 10, 100
	s.speed, s.state.SpeedPercent, s.originMs = 75, 75, 1000
	useSession(t, s, 0)
	at := func(songMs float64, loops int64) engine.Timing {
		return engine.Timing{Song: &engine.SongTime{Ms: songMs, Speed: 0.75, Loops: loops}}
	}
	trainerHit("kick", at(30_000, 6))
	trainerHit("kick", at(1000, 7))
	trainerHit("snare", at(3000, 7))
	now := time.Unix(50, 0)
	apply, finish := s.tickLocked(at(4700, 7), now)
	if apply != nil || finish != "" {
		t.Fatal("changed too soon")
	}
	apply, _ = s.tickLocked(at(1300, 8), now.Add(500*time.Millisecond))
	total := s.tally.Stats().Total
	if total.OnTime != 2 || total.Missed != 1 || s.state.Pass != 1 {
		t.Fatalf("%+v pass %d", total, s.state.Pass)
	}
	if apply == nil || s.speed != 85 || math.Abs(s.state.LastPass-100) > 0.01 {
		t.Fatalf("speed %g last pass %g", s.speed, s.state.LastPass)
	}
}

func TestAPausedSongMissesNothingAndSeekingAheadSkipsTheNotes(t *testing.T) {
	s := chartSession(t, drillSong, false)
	useSession(t, s, 0)
	now := time.Unix(10, 0)
	song := func(ms float64) engine.Timing {
		return engine.Timing{Song: &engine.SongTime{Ms: ms, Speed: 1}}
	}
	s.tickLocked(song(0), now)
	s.tickLocked(engine.Timing{}, now.Add(time.Second))
	if s.state.Phase != phasePaused {
		t.Fatal(s.state.Phase)
	}
	s.tickLocked(song(3000), now.Add(10*time.Second))
	s.tickLocked(song(3500), now.Add(10500*time.Millisecond))
	if total := s.tally.Stats().Total; total.Missed != 0 {
		t.Fatalf("notes that were skipped over were counted: %+v", total)
	}
	_, finish := s.tickLocked(song(4500), now.Add(11500*time.Millisecond))
	if finish == "" {
		t.Fatal("the chart did not finish")
	}
}

func TestCalibrationKeepsTheFirstHitOnEachBeat(t *testing.T) {
	s := newDrill(defaultTrainerSetup(), drillMeasure, "Calibration")
	s.waiting = true
	useSession(t, s, 55)
	trainerHit("snare", clickAt(40))
	trainerHit("snare", clickAt(0.1))
	for beat := range 18 {
		trainerHit("snare", clickAt(float64(beat+4)+0.08))
		trainerHit("snare", clickAt(float64(beat+4)+0.3))
	}
	if len(s.measured) != trainer.CalibrationBeats || math.Abs(s.measured[4]-40) > 1e-6 {
		t.Fatalf("%d %v", len(s.measured), s.measured[4])
	}
}

func TestSetupValuesStayInRange(t *testing.T) {
	got := cleanSetup(TrainerSetup{
		Mode: "x", Source: "y", Subdivision: 99, Level: "impossible", ChartID: "../../secret",
		SpeedPercent: 900, SpeedStep: -4, SpeedNeed: math.NaN(),
	})
	if got.Mode != drillTiming || got.Source != drillMetronome || got.Subdivision != 8 || got.Level != trainer.LevelNormal ||
		got.ChartID != "" || got.SpeedPercent != 200 || got.SpeedStep != 1 || got.SpeedNeed != 90 || got.SkipLanes == nil {
		t.Fatalf("%+v", got)
	}
}

func TestNotesPlayedPastAfterAPauseAreStillMissed(t *testing.T) {
	s := chartSession(t, drillSong, false)
	useSession(t, s, 0)
	now := time.Unix(10, 0)
	song := func(ms float64) engine.Timing {
		return engine.Timing{Song: &engine.SongTime{Ms: ms, Speed: 1}}
	}
	s.tickLocked(song(0), now)
	s.tickLocked(engine.Timing{}, now.Add(time.Second))
	for i := range 6 {
		s.tickLocked(song(float64(i)*500), now.Add(10*time.Second+time.Duration(i)*500*time.Millisecond))
	}
	if total := s.tally.Stats().Total; total.Missed != 2 {
		t.Fatalf("%+v", total)
	}
}

func TestChartFilesAreChosenByTheirEnding(t *testing.T) {
	folder := t.TempDir()
	score := `<score-partwise><part-list><score-part id="P1"><midi-instrument id="P1-I"><midi-channel>10</midi-channel><midi-unpitched>37</midi-unpitched></midi-instrument></score-part></part-list><part id="P1"><measure><attributes><divisions>1</divisions></attributes><note><unpitched><display-step>F</display-step><display-octave>4</display-octave></unpitched><duration>4</duration><instrument id="P1-I"/></note></measure></part></score-partwise>`
	path := filepath.Join(folder, "My groove.musicxml")
	if err := os.WriteFile(path, []byte(score), 0o600); err != nil {
		t.Fatal(err)
	}
	chart, err := parseChartFile(path)
	if err != nil || chart.Name != "My groove" || len(chart.Notes) != 1 || chart.Notes[0].Lane != trainer.LaneKick {
		t.Fatalf("%+v %v", chart, err)
	}
	other := filepath.Join(folder, "notes.txt")
	if err := os.WriteFile(other, []byte(score), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{other, folder, filepath.Join(folder, "missing.mid")} {
		if _, err := parseChartFile(bad); err == nil {
			t.Fatalf("%s was accepted", bad)
		}
	}
}
