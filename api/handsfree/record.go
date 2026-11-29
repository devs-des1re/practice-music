package handsfree

import (
	"math"
	"slices"
	"time"
)

const (
	maxTakeHits   = 2000
	suggestSlack  = 1.6
	suggestRound  = 50.0
	minSuggestGap = 150.0
)

type TakeHit struct {
	AtMs     float64 `json:"atMs"`
	Pad      string  `json:"pad"`
	Note     int     `json:"note"`
	Velocity int     `json:"velocity"`
}

func Suggest(hits []TakeHit) (Pattern, bool) {
	if len(hits) == 0 {
		return Pattern{}, false
	}
	type group struct {
		pads   []string
		count  int
		first  float64
		last   float64
		widest float64
	}
	chords := []group{}
	for _, hit := range hits {
		if n := len(chords); n > 0 && hit.AtMs-chords[n-1].last <= float64(defaultFlam.Milliseconds()) && !slices.Contains(chords[n-1].pads, hit.Pad) && chords[n-1].count == 1 {
			chords[n-1].pads = append(chords[n-1].pads, hit.Pad)
			chords[n-1].last = hit.AtMs
			continue
		}
		chords = append(chords, group{pads: []string{hit.Pad}, count: 1, first: hit.AtMs, last: hit.AtMs})
	}
	groups := []group{}
	for _, next := range chords {
		if n := len(groups); n > 0 && len(next.pads) == 1 && len(groups[n-1].pads) == 1 && groups[n-1].pads[0] == next.pads[0] {
			gap := next.first - groups[n-1].last
			groups[n-1].widest = math.Max(groups[n-1].widest, gap)
			groups[n-1].count++
			groups[n-1].last = next.last
			continue
		}
		groups = append(groups, next)
	}
	if len(groups) > maxSteps {
		groups = groups[len(groups)-maxSteps:]
	}
	room := func(gap float64) float64 {
		return math.Ceil(math.Max(minSuggestGap, gap*suggestSlack)/suggestRound) * suggestRound
	}
	pattern := Pattern{Unit: UnitMillis, Strict: true, QuietBefore: 1000}
	for i, g := range groups {
		step := Step{Match: HitMatch{Pads: []string{g.pads[0]}}, Min: g.count, Max: g.count}
		if len(g.pads) > 1 {
			step = Step{Min: 1, Max: 1}
			for _, pad := range g.pads {
				step.Together = append(step.Together, HitMatch{Pads: []string{pad}})
			}
		}
		if g.count > 1 {
			step.Gap = room(g.widest)
		}
		if i > 0 {
			step.After = room(g.first - groups[i-1].last)
		}
		pattern.Steps = append(pattern.Steps, step)
	}
	return pattern, true
}

type SimulatedAction struct {
	AtMs   float64        `json:"atMs"`
	Rule   string         `json:"rule"`
	Action string         `json:"action"`
	Label  string         `json:"label"`
	When   string         `json:"when"`
	Args   map[string]any `json:"args"`
}

type SimulationRule struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Fired  int    `json:"fired"`
	Reason string `json:"reason"`
}

type Simulation struct {
	Actions []SimulatedAction `json:"actions"`
	Rules   []SimulationRule  `json:"rules"`
	Log     []LogLine         `json:"log"`
}

type pretend struct {
	Host
	start   time.Time
	now     time.Time
	values  map[string]any
	actions []SimulatedAction
}

func (p *pretend) Perform(call Call) error {
	if len(p.actions) < maxTakeHits {
		p.actions = append(p.actions, SimulatedAction{
			AtMs: float64(p.now.Sub(p.start).Milliseconds()), Rule: call.Rule, Action: call.Action,
			Label: call.Label, When: call.When, Args: call.Args,
		})
	}
	switch call.Action {
	case "play":
		p.values["playing"] = true
	case "pause", "stop":
		p.values["playing"] = false
	case "toggle_play":
		p.values["playing"] = !Truthy(p.values["playing"])
	case "metronome":
		p.values["metronome_on"] = Truthy(call.Args["on"])
	case "record":
		p.values["recording"] = Truthy(call.Args["on"])
	}
	return nil
}

func (p *pretend) Read(name, arg string) (any, bool) {
	if v, ok := p.values[name]; ok {
		return v, true
	}
	return p.Host.Read(name, arg)
}

func Simulate(program Program, host Host, take []TakeHit, playing bool) Simulation {
	start := time.Unix(1_700_000_000, 0)
	stand := &pretend{Host: host, start: start, now: start, values: map[string]any{"playing": playing, "recording": false, "metronome_on": false}}
	m := New(stand)
	m.Load(program, start)
	m.armed = true
	runUntil := func(until time.Time) {
		for guard := 0; guard < 5000; guard++ {
			next, ok := m.NextDeadline()
			if !ok || next.After(until) {
				return
			}
			if next.Before(stand.now) {
				next = stand.now
			}
			stand.now = next
			m.Advance(next)
		}
	}
	end := start
	for i, hit := range take {
		if i >= maxTakeHits {
			break
		}
		at := start.Add(time.Duration(hit.AtMs * float64(time.Millisecond)))
		runUntil(at)
		stand.now = at
		m.Handle(Event{Kind: EventHit, Pad: hit.Pad, Note: hit.Note, Velocity: hit.Velocity}, at)
		end = at
	}
	runUntil(end.Add(30 * time.Second))
	out := Simulation{Actions: append([]SimulatedAction{}, stand.actions...), Rules: []SimulationRule{}, Log: m.Log()}
	for i, trace := range m.Traces() {
		out.Rules = append(out.Rules, SimulationRule{ID: trace.ID, Name: program.Rules[i].Name, Fired: trace.Fired, Reason: trace.Reason})
	}
	for i := range out.Log {
		out.Log[i].At -= start.UnixMilli()
	}
	return out
}
