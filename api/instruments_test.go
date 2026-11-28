package api

import (
	"testing"

	"practice-music/api/engine"
)

func TestOnlyTheLoadedSongCanClaimTheInstruments(t *testing.T) {
	t.Cleanup(func() {
		playerUpdate(func(p *PlayerState) { *p = defaultPlayerState() })
		detachInstruments()
	})
	detachInstruments()
	playerUpdate(func(p *PlayerState) { p.Loaded, p.SongID = true, 2 })
	if claimInstruments(SongInstruments{SongID: 1, Ready: true}) {
		t.Fatal("a song that is no longer loaded must not take over")
	}
	if got := InstrumentStream.Get().Song.SongID; got != 0 {
		t.Fatalf("state changed to song %d", got)
	}
	instrumentUpdate(func(s *InstrumentState) { s.Problem, s.ProblemSongID = "old trouble", 2 })
	if !claimInstruments(SongInstruments{SongID: 2, Ready: true}) {
		t.Fatal("the loaded song must be accepted")
	}
	if st := InstrumentStream.Get(); st.Song.SongID != 2 || st.Problem != "" {
		t.Fatalf("%+v", st)
	}
}

func TestInstrumentsBecomeActiveOnlyForTheSongTheEngineLoadedThemFor(t *testing.T) {
	t.Cleanup(func() {
		playerUpdate(func(p *PlayerState) { *p = defaultPlayerState() })
		detachInstruments()
	})
	playerUpdate(func(p *PlayerState) { p.Loaded, p.SongID, p.Path = true, 7, "/music/seven.wav" })
	if !claimInstruments(SongInstruments{SongID: 7, Ready: true, Loading: true}) {
		t.Fatal("claim refused")
	}
	handleStemsFrame(engine.StemsFrame{Path: "/music/other.wav", Active: true})
	if InstrumentStream.Get().Song.Active {
		t.Fatal("another song's instruments must be ignored")
	}
	handleStemsFrame(engine.StemsFrame{Path: "/music/seven.wav", Active: true})
	if got := InstrumentStream.Get().Song; !got.Active || got.Loading {
		t.Fatalf("%+v", got)
	}
	claimInstruments(SongInstruments{SongID: 7, Ready: true, Loading: true})
	handleStemsFrame(engine.StemsFrame{Path: "/music/seven.wav", Error: "bad file"})
	got := InstrumentStream.Get()
	if got.Song.Active || got.Song.Loading || got.Problem != "The instruments could not be loaded: bad file" {
		t.Fatalf("%+v", got)
	}
}

func TestCancellingOnlyStopsTheJobForThatSong(t *testing.T) {
	stopped := 0
	instrumentMu.Lock()
	instrumentStatus.Job = InstrumentJob{Running: true, SongID: 5}
	separationStop = func() { stopped++ }
	instrumentMu.Unlock()
	t.Cleanup(func() {
		instrumentUpdate(func(s *InstrumentState) { s.Job = InstrumentJob{} })
		separationStop = nil
	})
	cancelSeparationOf(4)
	cancelSeparationOf(5)
	if stopped != 1 {
		t.Fatalf("stopped %d times", stopped)
	}
}
