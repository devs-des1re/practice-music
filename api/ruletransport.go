package api

import (
	"sync"
	"time"

	"practice-music/api/library"
)

const (
	endSlackMs      = 250.0
	sectionCacheAge = 3 * time.Second
)

type transportWatch struct {
	mu        sync.Mutex
	songID    int64
	playing   bool
	loops     int64
	bar       int
	beat      int
	section   int64
	sections  []library.Section
	fetchedAt time.Time
}

type transportEvent struct {
	name   string
	number float64
	detail string
}

var watchedTransport transportWatch

func sectionAt(sections []library.Section, ms float64) (library.Section, bool) {
	var found library.Section
	ok := false
	for _, section := range sections {
		if ms < section.StartMs || ms >= section.EndMs {
			continue
		}
		if !ok || section.EndMs-section.StartMs < found.EndMs-found.StartMs {
			found, ok = section, true
		}
	}
	return found, ok
}

func (w *transportWatch) changes(st PlayerState, sections func(int64) []library.Section, now time.Time) []transportEvent {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := []transportEvent{}
	if st.SongID != w.songID {
		w.songID, w.playing, w.loops, w.bar, w.beat, w.section = st.SongID, false, st.Loops, 0, 0, 0
		w.sections, w.fetchedAt = nil, time.Time{}
	}
	if st.Playing != w.playing {
		w.playing = st.Playing
		switch {
		case st.Playing:
			out = append(out, transportEvent{name: "play"})
			w.bar, w.beat, w.section = 0, 0, 0
		case st.DurationMs > 0 && st.PositionMs >= st.DurationMs-endSlackMs:
			out = append(out, transportEvent{name: "end"}, transportEvent{name: "pause"})
		default:
			out = append(out, transportEvent{name: "pause"})
		}
	}
	if st.Loops > w.loops {
		out = append(out, transportEvent{name: "loop", number: float64(st.Loops)})
		w.bar, w.beat, w.section = 0, 0, 0
	}
	w.loops = st.Loops
	if !st.Playing || !st.Loaded {
		return out
	}
	if bar, beat, ok := barAndBeatAt(st.Grid, st.PositionMs); ok && (bar != w.bar || beat != w.beat) {
		out = append(out, transportEvent{name: "beat", number: float64(beat)})
		if bar != w.bar {
			out = append(out, transportEvent{name: "bar", number: float64(bar)})
		}
		w.bar, w.beat = bar, beat
	}
	if now.Sub(w.fetchedAt) > sectionCacheAge {
		w.sections, w.fetchedAt = sections(st.SongID), now
	}
	if section, ok := sectionAt(w.sections, st.PositionMs); ok {
		if section.ID != w.section {
			w.section = section.ID
			out = append(out, transportEvent{name: "section", detail: section.Name})
		}
	} else {
		w.section = 0
	}
	return out
}

func storedSections(songID int64) []library.Section {
	if lib == nil || songID == 0 {
		return nil
	}
	found, err := lib.Sections(songID)
	if err != nil {
		return nil
	}
	return found
}

func noteTransport(st PlayerState) {
	for _, event := range watchedTransport.changes(st, storedSections, time.Now()) {
		ruleTransport(event.name, event.number, event.detail)
		trainerTransport(event.name)
	}
}
