package api

import (
	"slices"
	"testing"
	"time"

	"practice-music/api/handsfree"
	"practice-music/api/library"
)

func names(events []transportEvent) []string {
	out := []string{}
	for _, e := range events {
		name := e.name
		if e.number != 0 {
			name += " " + handsfree.AsText(e.number)
		}
		if e.detail != "" {
			name += " " + e.detail
		}
		out = append(out, name)
	}
	return out
}

func TestSongEventsAreWorkedOutFromThePlayer(t *testing.T) {
	watch := &transportWatch{}
	sections := func(int64) []library.Section {
		return []library.Section{{ID: 1, Name: "Verse", StartMs: 0, EndMs: 8000}, {ID: 2, Name: "Fill", StartMs: 2000, EndMs: 3000}}
	}
	grid := library.Grid{Bpm: 120, BeatsPerBar: 4}
	st := PlayerState{Loaded: true, SongID: 7, DurationMs: 10_000, Grid: grid}
	now := time.Unix(100, 0)
	step := func(want ...string) {
		t.Helper()
		if got := names(watch.changes(st, sections, now)); !slices.Equal(got, want) {
			t.Fatalf("%v, want %v", got, want)
		}
	}
	step()
	st.Playing = true
	step("play", "beat 1", "bar 1", "section Verse")
	st.PositionMs = 400
	step()
	st.PositionMs = 600
	step("beat 2")
	st.PositionMs = 2100
	step("beat 1", "bar 2", "section Fill")
	st.PositionMs = 3100
	step("beat 3", "section Verse")
	st.PositionMs, st.Loops = 100, 1
	step("loop 1", "beat 1", "bar 1", "section Verse")
	st.Playing, st.PositionMs = false, 400
	step("pause")
	st.Playing, st.PositionMs = true, 9000
	step("play", "beat 3", "bar 5")
	st.Playing, st.PositionMs = false, 9990
	step("end", "pause")
}

func TestBarsAndTheNextBoundary(t *testing.T) {
	grid := library.Grid{Bpm: 120, OffsetMs: 100, BeatsPerBar: 4, Downbeat: 1}
	if start, ok := barStartMs(grid, 3); !ok || start != 4600 {
		t.Fatalf("%v", start)
	}
	if bar, beat, _ := barAndBeatAt(grid, 4600); bar != 3 || beat != 1 {
		t.Fatalf("%d %d", bar, beat)
	}
	if bar, beat, _ := barAndBeatAt(grid, 100); bar != 0 || beat != 4 {
		t.Fatalf("%d %d", bar, beat)
	}
	if at, _ := nextBoundaryMs(grid, 4600, handsfree.WhenBar); at != 6600 {
		t.Fatalf("%v", at)
	}
	if at, _ := nextBoundaryMs(grid, 4700, handsfree.WhenBeat); at != 5100 {
		t.Fatalf("%v", at)
	}
	if _, ok := nextBoundaryMs(library.Grid{}, 0, handsfree.WhenBar); ok {
		t.Fatal("no grid, no boundary")
	}
}

func TestChannelNamesPointAtTheRightStrips(t *testing.T) {
	for name, want := range map[string]int{"song": 0, "click": 1, "in1": 2, "in4": 5, "drums": 6} {
		if got, ok := channelIndex(name); !ok || got != want {
			t.Errorf("%s: %d %v", name, got, ok)
		}
	}
	for _, name := range handsfree.Channels {
		if _, ok := channelIndex(name); !ok && name != "master" {
			t.Errorf("%s has no strip", name)
		}
	}
}

func TestAMessageFromARuleIsSentToTheScreenAtOnce(t *testing.T) {
	hub := &ruleHub{commands: make(chan func(*handsfree.Machine), 4)}
	hub.addFeedback("message", "Ready", "info")
	if len(hub.commands) != 1 {
		t.Fatalf("%d publishes asked for, want 1", len(hub.commands))
	}
}
