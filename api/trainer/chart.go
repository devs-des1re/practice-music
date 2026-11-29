package trainer

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"practice-music/api/refusal"
)

const (
	SourceMIDI     = "midi"
	SourceMusicXML = "musicxml"
	SourceGrid     = "grid"
	SourceSheet    = "sheet"

	MinBpm = 20.0
	MaxBpm = 400.0

	MaxBars  = 2000
	MaxNotes = 30000

	maxName     = 120
	maxWarnings = 12
	maxBarBeats = 32.0
	sameBeat    = 1e-4
)

const (
	LaneCrash = "crash"
	LaneRide  = "ride"
	LaneHiHat = "hihat"
	LaneTom1  = "tom1"
	LaneTom2  = "tom2"
	LaneFloor = "floor"
	LaneSnare = "snare"
	LanePedal = "pedal"
	LaneKick  = "kick"
)

type Lane struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Pad   string `json:"pad"`
}

var lanes = []Lane{
	{LaneCrash, "Crash", "crash1"},
	{LaneRide, "Ride", "ride"},
	{LaneHiHat, "Hi-hat", "hihat_closed"},
	{LaneTom1, "High tom", "tom1"},
	{LaneTom2, "Mid tom", "tom2"},
	{LaneFloor, "Floor tom", "floor_tom"},
	{LaneSnare, "Snare", "snare"},
	{LanePedal, "Hat pedal", "hihat_pedal"},
	{LaneKick, "Kick", "kick"},
}

var padLanes = map[string]string{
	"kick": LaneKick, "snare": LaneSnare, "snare_rim": LaneSnare,
	"hihat_closed": LaneHiHat, "hihat_open": LaneHiHat, "hihat_pedal": LanePedal,
	"tom1": LaneTom1, "tom2": LaneTom2, "floor_tom": LaneFloor, "tom3": LaneFloor,
	"crash1": LaneCrash, "crash2": LaneCrash, "china": LaneCrash,
	"ride": LaneRide, "ride_bell": LaneRide,
}

var noteLanes = map[int]string{
	35: LaneKick, 36: LaneKick,
	37: LaneSnare, 38: LaneSnare, 39: LaneSnare, 40: LaneSnare,
	22: LaneHiHat, 26: LaneHiHat, 42: LaneHiHat, 46: LaneHiHat,
	44: LanePedal,
	48: LaneTom1, 50: LaneTom1,
	45: LaneTom2, 47: LaneTom2,
	41: LaneFloor, 43: LaneFloor, 58: LaneFloor,
	49: LaneCrash, 52: LaneCrash, 55: LaneCrash, 57: LaneCrash,
	51: LaneRide, 53: LaneRide, 59: LaneRide,
}

func Lanes() []Lane { return slices.Clone(lanes) }

func LaneForPad(pad string) string { return padLanes[pad] }

func LaneForNote(note int) (string, bool) { return noteLanes[note], note == 46 || note == 26 }

func laneIndex(id string) int {
	return slices.IndexFunc(lanes, func(l Lane) bool { return l.ID == id })
}

type Note struct {
	Beat     float64 `json:"beat"`
	Lane     string  `json:"lane"`
	Open     bool    `json:"open"`
	Velocity int     `json:"velocity"`
}

type Bar struct {
	Start     float64 `json:"start"`
	Beats     float64 `json:"beats"`
	Signature string  `json:"signature"`
}

type Chart struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Source   string   `json:"source"`
	Bpm      float64  `json:"bpm"`
	Bars     []Bar    `json:"bars"`
	Notes    []Note   `json:"notes"`
	Warnings []string `json:"warnings"`
}

func SignatureBeats(count, unit int) float64 {
	if count <= 0 || unit <= 0 {
		return 4
	}
	return float64(count) * 4 / float64(unit)
}

func EvenBars(count, perBar, unit int) []Bar {
	out := make([]Bar, 0, count)
	beats := SignatureBeats(perBar, unit)
	for i := range count {
		out = append(out, Bar{Start: float64(i) * beats, Beats: beats, Signature: fmt.Sprintf("%d/%d", perBar, unit)})
	}
	return out
}

func (c Chart) Length() float64 {
	if len(c.Bars) == 0 {
		return 0
	}
	last := c.Bars[len(c.Bars)-1]
	return last.Start + last.Beats
}

func (c Chart) Region(from, to int) (float64, float64, int, int) {
	count := len(c.Bars)
	if count == 0 {
		return 0, 0, 0, 0
	}
	if from < 1 || from > count {
		from = 1
	}
	if to < from || to > count {
		to = count
	}
	last := c.Bars[to-1]
	return c.Bars[from-1].Start, last.Start + last.Beats, from, to
}

func clipped(text string, limit int) string {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit])
}

func (c *Chart) Warn(text string) {
	if len(c.Warnings) < maxWarnings && !slices.Contains(c.Warnings, text) {
		c.Warnings = append(c.Warnings, text)
	}
}

func (c *Chart) Normalize() error {
	c.Name = clipped(c.Name, maxName)
	if c.Name == "" {
		c.Name = "Untitled chart"
	}
	if !slices.Contains([]string{SourceMIDI, SourceMusicXML, SourceGrid, SourceSheet}, c.Source) {
		c.Source = SourceGrid
	}
	if math.IsNaN(c.Bpm) || c.Bpm <= 0 {
		c.Bpm = 100
	}
	c.Bpm = math.Round(min(MaxBpm, max(MinBpm, c.Bpm))*100) / 100
	if len(c.Bars) == 0 {
		return refusal.New("the chart has no bars")
	}
	if len(c.Bars) > MaxBars {
		return refusal.Errorf("the chart has more than %d bars", MaxBars)
	}
	at := 0.0
	for i := range c.Bars {
		beats := c.Bars[i].Beats
		if math.IsNaN(beats) || beats <= 0 || beats > maxBarBeats {
			return refusal.Errorf("bar %d has an unusable length", i+1)
		}
		c.Bars[i].Start = at
		c.Bars[i].Signature = clipped(c.Bars[i].Signature, 8)
		at += beats
	}
	if len(c.Notes) > MaxNotes {
		return refusal.Errorf("the chart has more than %d notes", MaxNotes)
	}
	kept := make([]Note, 0, len(c.Notes))
	for _, note := range c.Notes {
		if math.IsNaN(note.Beat) || note.Beat < -sameBeat || note.Beat >= at-sameBeat || laneIndex(note.Lane) < 0 {
			continue
		}
		note.Beat = max(0, note.Beat)
		note.Velocity = min(127, max(0, note.Velocity))
		note.Open = note.Open && note.Lane == LaneHiHat
		kept = append(kept, note)
	}
	slices.SortStableFunc(kept, func(a, b Note) int {
		if math.Abs(a.Beat-b.Beat) > sameBeat {
			return cmp.Compare(a.Beat, b.Beat)
		}
		return cmp.Compare(laneIndex(a.Lane), laneIndex(b.Lane))
	})
	c.Notes = slices.CompactFunc(kept, func(a, b Note) bool {
		return a.Lane == b.Lane && math.Abs(a.Beat-b.Beat) <= sameBeat
	})
	if c.Warnings == nil {
		c.Warnings = []string{}
	}
	return nil
}
