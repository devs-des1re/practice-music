package trainer

import (
	"math"
	"slices"
)

const (
	OnTime = "ontime"
	Early  = "early"
	Late   = "late"
	Missed = "missed"
	Extra  = "extra"

	LevelRelaxed = "relaxed"
	LevelNormal  = "normal"
	LevelStrict  = "strict"

	HistogramBins = 21
)

type Windows struct {
	GoodMs  float64 `json:"goodMs"`
	MatchMs float64 `json:"matchMs"`
}

func WindowsFor(level string) Windows {
	switch level {
	case LevelRelaxed:
		return Windows{GoodMs: 45, MatchMs: 150}
	case LevelStrict:
		return Windows{GoodMs: 18, MatchMs: 90}
	default:
		return Windows{GoodMs: 30, MatchMs: 120}
	}
}

func (w Windows) judge(offsetMs float64) string {
	switch {
	case math.Abs(offsetMs) <= w.GoodMs:
		return OnTime
	case offsetMs < 0:
		return Early
	default:
		return Late
	}
}

type Judgement struct {
	Seq       int     `json:"seq"`
	Lane      string  `json:"lane"`
	PlayBeat  float64 `json:"playBeat"`
	ChartBeat float64 `json:"chartBeat"`
	OffsetMs  float64 `json:"offsetMs"`
	Result    string  `json:"result"`
	Pass      int     `json:"pass"`
}

type Scorer struct {
	windows     Windows
	subdivision int
	notes       []Note
	start       float64
	length      float64
	loop        bool
	matched     map[int]bool
	cursor      int
	sequence    int
}

func NewChartScorer(chart Chart, start, end float64, loop bool, skip []string, windows Windows) *Scorer {
	notes := []Note{}
	for _, note := range chart.Notes {
		if note.Beat >= start-sameBeat && note.Beat < end-sameBeat && !slices.Contains(skip, note.Lane) {
			note.Beat -= start
			notes = append(notes, note)
		}
	}
	return &Scorer{windows: windows, notes: notes, start: start, length: end - start, loop: loop, matched: map[int]bool{}}
}

func NewTimingScorer(subdivision int, windows Windows) *Scorer {
	return &Scorer{windows: windows, subdivision: max(1, subdivision), matched: map[int]bool{}}
}

func (s *Scorer) Timing() bool { return s.subdivision > 0 }

func (s *Scorer) Length() float64 { return s.length }

func (s *Scorer) Count() int { return len(s.notes) }

func (s *Scorer) noteAt(index int) (float64, Note, int, bool) {
	n := len(s.notes)
	if index < 0 || n == 0 || (!s.loop && index >= n) {
		return 0, Note{}, 0, false
	}
	pass := index / n
	note := s.notes[index%n]
	return float64(pass)*s.length + note.Beat, note, pass, true
}

func (s *Scorer) passOf(playBeat float64) int {
	if !s.loop || s.length <= 0 {
		return 0
	}
	return max(0, int(math.Floor(playBeat/s.length)))
}

func (s *Scorer) judged(lane string, playBeat, chartBeat, offsetMs float64, result string, pass int) Judgement {
	s.sequence++
	return Judgement{
		Seq: s.sequence, Lane: lane, PlayBeat: playBeat, ChartBeat: chartBeat,
		OffsetMs: math.Round(offsetMs*10) / 10, Result: result, Pass: pass,
	}
}

func (s *Scorer) Hit(lane string, playBeat, msPerBeat float64) (Judgement, bool) {
	if lane == "" || msPerBeat <= 0 {
		return Judgement{}, false
	}
	if s.Timing() {
		step := 1 / float64(s.subdivision)
		grid := math.Round(playBeat/step) * step
		offset := (playBeat - grid) * msPerBeat
		result := s.windows.judge(offset)
		if math.Abs(offset) > s.windows.MatchMs {
			result = Extra
		}
		return s.judged(lane, playBeat, grid, offset, result, 0), true
	}
	reach := s.windows.MatchMs / msPerBeat
	if playBeat < -reach || (!s.loop && playBeat > s.length+reach) {
		return Judgement{}, false
	}
	best, bestGap, bestOffset := -1, math.Inf(1), 0.0
	n := len(s.notes)
	if n > 0 {
		first := (s.passOf(playBeat) - 1) * n
		for index := max(0, first); index < first+3*n; index++ {
			at, note, _, ok := s.noteAt(index)
			if !ok {
				break
			}
			if note.Lane != lane || s.matched[index] || index < s.cursor {
				continue
			}
			offset := (playBeat - at) * msPerBeat
			if gap := math.Abs(offset); gap <= s.windows.MatchMs && gap < bestGap {
				best, bestGap, bestOffset = index, gap, offset
			}
		}
	}
	if best < 0 {
		chartBeat := playBeat - float64(s.passOf(playBeat))*s.length + s.start
		return s.judged(lane, playBeat, chartBeat, 0, Extra, s.passOf(playBeat)), true
	}
	s.matched[best] = true
	at, note, pass, _ := s.noteAt(best)
	return s.judged(lane, at, note.Beat+s.start, bestOffset, s.windows.judge(bestOffset), pass), true
}

func (s *Scorer) Advance(playBeat, msPerBeat float64) []Judgement {
	out := []Judgement{}
	if s.Timing() || msPerBeat <= 0 {
		return out
	}
	reach := s.windows.MatchMs / msPerBeat
	for {
		at, note, pass, ok := s.noteAt(s.cursor)
		if !ok || at+reach >= playBeat {
			return out
		}
		if !s.matched[s.cursor] {
			out = append(out, s.judged(note.Lane, at, note.Beat+s.start, 0, Missed, pass))
		}
		delete(s.matched, s.cursor)
		s.cursor++
	}
}

func (s *Scorer) CompletedPasses() int {
	if len(s.notes) == 0 {
		return 0
	}
	return s.cursor / len(s.notes)
}

func (s *Scorer) Done(playBeat, msPerBeat float64) bool {
	return !s.Timing() && !s.loop && msPerBeat > 0 && playBeat > s.length+s.windows.MatchMs/msPerBeat
}

func (s *Scorer) Jump(playBeat float64) {
	if s.Timing() || len(s.notes) == 0 {
		return
	}
	n := len(s.notes)
	index := s.passOf(playBeat) * n
	for {
		at, _, _, ok := s.noteAt(index)
		if !ok || at >= playBeat-sameBeat {
			break
		}
		index++
	}
	s.cursor = index
	clear(s.matched)
}

type LaneStats struct {
	Lane     string  `json:"lane"`
	Hits     int     `json:"hits"`
	OnTime   int     `json:"onTime"`
	Early    int     `json:"early"`
	Late     int     `json:"late"`
	Missed   int     `json:"missed"`
	Extra    int     `json:"extra"`
	MeanMs   float64 `json:"meanMs"`
	SpreadMs float64 `json:"spreadMs"`
	Accuracy float64 `json:"accuracy"`
}

type Stats struct {
	Total     LaneStats   `json:"total"`
	Lanes     []LaneStats `json:"lanes"`
	Histogram []int       `json:"histogram"`
}

type sums struct {
	stats   LaneStats
	measure int
	mean    float64
	square  float64
}

func (s *sums) add(j Judgement) {
	switch j.Result {
	case OnTime:
		s.stats.OnTime++
	case Early:
		s.stats.Early++
	case Late:
		s.stats.Late++
	case Missed:
		s.stats.Missed++
	case Extra:
		s.stats.Extra++
	}
	if j.Result != Missed {
		s.stats.Hits++
	}
	if j.Result == OnTime || j.Result == Early || j.Result == Late {
		s.measure++
		delta := j.OffsetMs - s.mean
		s.mean += delta / float64(s.measure)
		s.square += delta * (j.OffsetMs - s.mean)
	}
}

func (s *sums) result() LaneStats {
	out := s.stats
	if s.measure > 0 {
		out.MeanMs = math.Round(s.mean*10) / 10
		out.SpreadMs = math.Round(math.Sqrt(s.square/float64(s.measure))*10) / 10
	}
	if judged := out.OnTime + out.Early + out.Late + out.Missed + out.Extra; judged > 0 {
		out.Accuracy = math.Round(float64(out.OnTime)*1000/float64(judged)) / 10
	}
	return out
}

type Tally struct {
	windows   Windows
	total     sums
	lanes     map[string]*sums
	histogram []int
}

func NewTally(windows Windows) *Tally {
	return &Tally{windows: windows, lanes: map[string]*sums{}, histogram: make([]int, HistogramBins)}
}

func (t *Tally) Add(j Judgement) {
	t.total.add(j)
	lane := t.lanes[j.Lane]
	if lane == nil {
		lane = &sums{stats: LaneStats{Lane: j.Lane}}
		t.lanes[j.Lane] = lane
	}
	lane.add(j)
	if j.Result == OnTime || j.Result == Early || j.Result == Late {
		share := (j.OffsetMs + t.windows.MatchMs) / (2 * t.windows.MatchMs)
		bin := min(HistogramBins-1, max(0, int(share*HistogramBins)))
		t.histogram[bin]++
	}
}

func (t *Tally) Stats() Stats {
	out := Stats{Total: t.total.result(), Lanes: []LaneStats{}, Histogram: slices.Clone(t.histogram)}
	for _, lane := range lanes {
		if found := t.lanes[lane.ID]; found != nil {
			out.Lanes = append(out.Lanes, found.result())
		}
	}
	return out
}

func EmptyStats() Stats { return NewTally(WindowsFor(LevelNormal)).Stats() }
