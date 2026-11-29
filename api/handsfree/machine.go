package handsfree

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

const (
	maxHistory          = 256
	historyAge          = 5 * time.Minute
	maxActionsPerSecond = 40
	maxLogLines         = 100

	EventHit       = "hit"
	EventChoke     = "choke"
	EventPedal     = "pedal"
	EventKeyDown   = "key_down"
	EventKeyUp     = "key_up"
	EventTransport = "transport"
)

type Call struct {
	Action string
	Label  string
	Args   map[string]any
	When   string
	Rule   string
}

type Host interface {
	Perform(call Call) error
	Read(name, arg string) (any, bool)
	Beat() time.Duration
	Until(boundary string) (time.Duration, bool)
	PadLabel(pad string) string
	InScope(scope Scope) bool
}

type Event struct {
	Kind     string
	Pad      string
	Note     int
	Velocity int
	Value    int
	Name     string
	Number   float64
	Detail   string
}

type LogLine struct {
	At   int64  `json:"at"`
	Tone string `json:"tone"`
	Text string `json:"text"`
}

type RuleTrace struct {
	ID       string `json:"id"`
	Progress int    `json:"progress"`
	Total    int    `json:"total"`
	Reason   string `json:"reason"`
	Fired    int    `json:"fired"`
	FiredAt  int64  `json:"firedAt"`
	Running  bool   `json:"running"`
	Block    string `json:"block"`
}

type ruleState struct {
	floor      int
	progress   int
	reason     string
	fired      int
	firedAt    time.Time
	readyAt    time.Time
	nextTimer  time.Time
	silentDone bool
}

type waitingQuiet struct {
	rule     string
	deadline time.Time
	match    Match
	base     int
}

type held struct {
	since time.Time
	fired map[string]bool
}

type pendingArm struct{ on bool }

type Machine struct {
	host       Host
	program    Program
	armed      bool
	variables  map[string]any
	history    []Hit
	dropped    int
	pedal      int
	states     map[string]*ruleState
	runs       []*run
	faders     []*fader
	quiet      []waitingQuiet
	keys       map[string]*held
	recent     []time.Time
	log        []LogLine
	lastBlock  map[string]string
	pendingArm *pendingArm
	OnArm      func(on bool)
}

func New(host Host) *Machine {
	m := &Machine{host: host}
	m.Load(Program{Version: FileVersion}, time.Time{})
	return m
}

func (m *Machine) Load(program Program, now time.Time) {
	m.program = program
	m.variables = map[string]any{}
	for _, v := range program.Variables {
		m.variables[v.Name] = v.Initial
	}
	m.states = map[string]*ruleState{}
	for _, rule := range program.Rules {
		state := &ruleState{floor: m.dropped + len(m.history), silentDone: true}
		if rule.Trigger.Type == TriggerTimer {
			state.nextTimer = now.Add(m.millis(rule.Trigger.Millis))
		}
		m.states[rule.ID] = state
	}
	m.runs, m.faders, m.quiet = nil, nil, nil
	m.keys = map[string]*held{}
	m.lastBlock = map[string]string{}
}

func (m *Machine) Armed() bool { return m.armed }

func (m *Machine) say(now time.Time, tone, text string) {
	m.log = append(m.log, LogLine{At: now.UnixMilli(), Tone: tone, Text: text})
	if len(m.log) > maxLogLines {
		m.log = slices.Clone(m.log[len(m.log)-maxLogLines:])
	}
}

func (m *Machine) applyPendingArm(now time.Time) {
	change := m.pendingArm
	m.pendingArm = nil
	if change != nil {
		m.SetArmed(change.on, now)
		if m.OnArm != nil {
			m.OnArm(change.on)
		}
	}
}

func (m *Machine) always(id string) bool {
	at := slices.IndexFunc(m.program.Rules, func(r Rule) bool { return r.ID == id })
	return at >= 0 && m.program.Rules[at].Always
}

func (m *Machine) SetArmed(on bool, now time.Time) {
	if on == m.armed {
		return
	}
	m.armed = on
	name := "armed"
	if !on {
		name = "disarmed"
		m.stopRuns(func(r *run) bool { return !m.always(r.rule) })
		m.quiet = slices.DeleteFunc(m.quiet, func(q waitingQuiet) bool { return !m.always(q.rule) })
		m.faders = nil
		m.reap()
	} else {
		for _, rule := range m.program.Rules {
			if rule.Trigger.Type == TriggerTimer {
				m.states[rule.ID].nextTimer = now.Add(m.millis(rule.Trigger.Millis))
			}
		}
	}
	m.say(now, "info", "Hands-free "+name+".")
	m.Handle(Event{Kind: EventTransport, Name: name}, now)
}

func (m *Machine) Panic(now time.Time) {
	m.runs, m.faders, m.quiet = nil, nil, nil
	m.keys = map[string]*held{}
	m.say(now, "info", "Every rule was stopped.")
}

func (m *Machine) ordered() []Rule {
	rules := slices.Clone(m.program.Rules)
	slices.SortStableFunc(rules, func(a, b Rule) int { return cmp.Compare(b.Priority, a.Priority) })
	return rules
}

func (m *Machine) blocked(rule Rule, now time.Time) string {
	switch {
	case !rule.Enabled:
		return "it is switched off"
	case !m.armed && !rule.Always:
		return "hands-free is not armed"
	case !m.host.InScope(rule.Scope):
		return "it only works for " + rule.Scope.Label
	}
	state := m.states[rule.ID]
	if state != nil && now.Before(state.readyAt) {
		return "it is resting for another " + seconds(state.readyAt.Sub(now))
	}
	return ""
}

func (m *Machine) fire(rule Rule, ctx context, now time.Time) bool {
	state := m.states[rule.ID]
	if reason := m.blocked(rule, now); reason != "" {
		state.reason = reason
		return false
	}
	if rule.Condition != nil && !Truthy(m.eval(rule.Condition, &ctx, now)) {
		state.reason = "it matched, but its condition was not true"
		return false
	}
	if active := m.running(rule.ID); active > 0 {
		switch rule.WhenRunning {
		case "restart":
			m.stopRuns(func(r *run) bool { return r.rule == rule.ID })
		case "again":
			if active >= maxRunsPerRule {
				state.reason = "it is already running as many times as allowed"
				return false
			}
		default:
			state.reason = "it matched while it was still running"
			return false
		}
	}
	state.reason = ""
	state.fired++
	state.firedAt = now
	state.readyAt = now.Add(m.millis(rule.Cooldown))
	state.progress = 0
	m.say(now, "good", rule.Name+" started.")
	m.start(&run{rule: rule.ID, name: rule.Name, stack: []*frame{{list: rule.Actions}}, ctx: ctx}, now)
	return true
}

func (m *Machine) addHit(hit Hit) {
	m.history = append(m.history, hit)
	cut := 0
	if len(m.history) > maxHistory {
		cut = len(m.history) - maxHistory
	}
	for cut < len(m.history)-1 && hit.At.Sub(m.history[cut].At) > historyAge {
		cut++
	}
	if cut > 0 {
		m.history = slices.Clone(m.history[cut:])
		m.dropped += cut
	}
}

func (m *Machine) match(rule Rule) PatternResult {
	state := m.states[rule.ID]
	floor := max(0, state.floor-m.dropped)
	return MatchPattern(*rule.Trigger.Pattern, m.history, floor, m.host.Beat(), m.host.PadLabel)
}

func (m *Machine) scaled(p *Pattern, value float64) time.Duration {
	if p.Unit == UnitBeats {
		return clampDuration(time.Duration(value * float64(m.host.Beat())))
	}
	return m.millis(value)
}

func (m *Machine) onHit(hit Hit, now time.Time) {
	m.addHit(hit)
	for _, q := range m.quiet {
		if state := m.states[q.rule]; state != nil {
			state.reason = "another hit came before the quiet after the pattern was over"
		}
	}
	m.quiet = nil
	waiting := slices.Clone(m.runs)
	for _, r := range waiting {
		if r.waiting != nil && !r.done && r.waiting.match.Matches(hit) {
			r.ctx.velocity, r.ctx.pad = hit.Velocity, hit.Pad
			m.resume(r, now)
		}
	}
	m.reap()
	blockedBelow := -1000
	for _, rule := range m.ordered() {
		state := m.states[rule.ID]
		if rule.Trigger.Type == TriggerSilence {
			state.silentDone = false
		}
		if rule.Trigger.Type != TriggerPattern || !rule.Enabled {
			continue
		}
		result := m.match(rule)
		state.progress = result.Progress
		if !result.Matched {
			if result.Reason != "" {
				state.reason = result.Reason
			}
			continue
		}
		if rule.Priority < blockedBelow {
			state.reason = "a rule with a higher priority took that hit"
			continue
		}
		end := m.dropped + result.Match.End + 1
		if after := rule.Trigger.Pattern.QuietAfter; after > 0 {
			m.quiet = append(m.quiet, waitingQuiet{
				rule: rule.ID, deadline: now.Add(m.scaled(rule.Trigger.Pattern, after)), match: result.Match, base: end,
			})
			state.reason = ""
			if rule.Exclusive && m.blocked(rule, now) == "" {
				blockedBelow = max(blockedBelow, rule.Priority)
			}
			continue
		}
		if m.fire(rule, context{velocity: hit.Velocity, pad: hit.Pad}, now) {
			state.floor = end
			if rule.Exclusive {
				blockedBelow = max(blockedBelow, rule.Priority)
			}
		}
	}
}

func (m *Machine) simple(now time.Time, ctx context, wanted func(Rule) bool) {
	for _, rule := range m.ordered() {
		if rule.Enabled && wanted(rule) {
			m.fire(rule, ctx, now)
		}
	}
}

func (m *Machine) Handle(event Event, now time.Time) {
	defer m.reap()
	switch event.Kind {
	case EventHit:
		m.onHit(Hit{At: now, Pad: event.Pad, Note: event.Note, Velocity: event.Velocity}, now)
	case EventChoke:
		hit := Hit{At: now, Pad: event.Pad, Note: event.Note, Velocity: 127}
		m.simple(now, context{pad: event.Pad}, func(r Rule) bool {
			return r.Trigger.Type == TriggerChoke && r.Trigger.Match.Matches(hit)
		})
	case EventPedal:
		before := m.pedal
		m.pedal = event.Value
		m.simple(now, context{velocity: event.Value}, func(r Rule) bool {
			if r.Trigger.Type != TriggerPedal {
				return false
			}
			line := int(r.Trigger.Number)
			if r.Trigger.Above {
				return before < line && event.Value >= line
			}
			return before > line && event.Value <= line
		})
	case EventKeyDown, EventKeyUp:
		down := event.Kind == EventKeyDown
		if down {
			if m.keys[event.Name] != nil {
				return
			}
			m.keys[event.Name] = &held{since: now, fired: map[string]bool{}}
		} else {
			delete(m.keys, event.Name)
		}
		edge := EdgeDown
		if !down {
			edge = EdgeUp
		}
		m.simple(now, context{}, func(r Rule) bool {
			return r.Trigger.Type == TriggerKey && r.Trigger.Edge == edge && strings.EqualFold(r.Trigger.Key, event.Name)
		})
	case EventTransport:
		m.simple(now, context{}, func(r Rule) bool {
			t := r.Trigger
			if t.Type != TriggerTransport || t.Event != event.Name {
				return false
			}
			if t.Number > 0 && t.Number != event.Number {
				return false
			}
			return t.Name == "" || strings.EqualFold(t.Name, event.Detail)
		})
	}
}

func (m *Machine) Advance(now time.Time) {
	defer m.reap()
	due := []waitingQuiet{}
	m.quiet = slices.DeleteFunc(m.quiet, func(q waitingQuiet) bool {
		if now.Before(q.deadline) {
			return false
		}
		due = append(due, q)
		return true
	})
	for _, q := range due {
		at := slices.IndexFunc(m.program.Rules, func(r Rule) bool { return r.ID == q.rule })
		if at < 0 {
			continue
		}
		velocity, pad := q.match.Velocity, ""
		if n := len(m.history); n > 0 {
			pad = m.history[n-1].Pad
		}
		if m.fire(m.program.Rules[at], context{velocity: velocity, pad: pad}, now) {
			m.states[q.rule].floor = q.base
		}
	}
	for _, rule := range m.ordered() {
		if !rule.Enabled {
			continue
		}
		state := m.states[rule.ID]
		switch rule.Trigger.Type {
		case TriggerSilence:
			if n := len(m.history); n > 0 && !state.silentDone && now.Sub(m.history[n-1].At) >= m.millis(rule.Trigger.Millis) {
				state.silentDone = true
				m.fire(rule, context{}, now)
			}
		case TriggerTimer:
			if (m.armed || rule.Always) && !now.Before(state.nextTimer) {
				state.nextTimer = now.Add(m.millis(rule.Trigger.Millis))
				m.fire(rule, context{}, now)
			}
		case TriggerKey:
			if rule.Trigger.Edge != EdgeHold {
				continue
			}
			for name, hold := range m.keys {
				if strings.EqualFold(name, rule.Trigger.Key) && !hold.fired[rule.ID] && now.Sub(hold.since) >= m.millis(rule.Trigger.Millis) {
					hold.fired[rule.ID] = true
					m.fire(rule, context{}, now)
				}
			}
		}
	}
	for _, r := range slices.Clone(m.runs) {
		switch {
		case r.done:
		case r.waiting != nil:
			if !r.waiting.deadline.IsZero() && !now.Before(r.waiting.deadline) {
				m.say(now, "info", r.name+" gave up waiting for a hit.")
				r.done = true
			}
		case !r.wake.IsZero() && !now.Before(r.wake):
			m.resume(r, now)
		}
	}
	m.stepFaders(now)
}

func (m *Machine) NextDeadline() (time.Time, bool) {
	var next time.Time
	consider := func(at time.Time) {
		if !at.IsZero() && (next.IsZero() || at.Before(next)) {
			next = at
		}
	}
	for _, q := range m.quiet {
		consider(q.deadline)
	}
	for _, f := range m.faders {
		consider(f.next)
	}
	for _, r := range m.runs {
		if r.waiting != nil {
			consider(r.waiting.deadline)
		} else {
			consider(r.wake)
		}
	}
	for _, rule := range m.program.Rules {
		if !rule.Enabled {
			continue
		}
		state := m.states[rule.ID]
		switch rule.Trigger.Type {
		case TriggerSilence:
			if n := len(m.history); n > 0 && !state.silentDone {
				consider(m.history[n-1].At.Add(m.millis(rule.Trigger.Millis)))
			}
		case TriggerTimer:
			if m.armed || rule.Always {
				consider(state.nextTimer)
			}
		case TriggerKey:
			if rule.Trigger.Edge != EdgeHold {
				continue
			}
			for name, hold := range m.keys {
				if strings.EqualFold(name, rule.Trigger.Key) && !hold.fired[rule.ID] {
					consider(hold.since.Add(m.millis(rule.Trigger.Millis)))
				}
			}
		}
	}
	return next, !next.IsZero()
}

func (m *Machine) Traces() []RuleTrace {
	out := []RuleTrace{}
	for _, rule := range m.program.Rules {
		state := m.states[rule.ID]
		total := 0
		if rule.Trigger.Pattern != nil {
			total = len(rule.Trigger.Pattern.Steps)
		}
		trace := RuleTrace{
			ID: rule.ID, Progress: state.progress, Total: total, Reason: state.reason, Fired: state.fired,
			Running: m.running(rule.ID) > 0,
		}
		if !state.firedAt.IsZero() {
			trace.FiredAt = state.firedAt.UnixMilli()
		}
		if trace.Running {
			trace.Block = m.lastBlock[rule.ID]
		}
		out = append(out, trace)
	}
	return out
}

func (m *Machine) Log() []LogLine { return append([]LogLine{}, m.log...) }

func (m *Machine) ClearLog() { m.log = nil }

func (m *Machine) Keys() []string {
	out := []string{}
	for _, rule := range m.program.Rules {
		if rule.Enabled && rule.Trigger.Type == TriggerKey && (m.armed || rule.Always) {
			if !slices.Contains(out, rule.Trigger.Key) {
				out = append(out, rule.Trigger.Key)
			}
		}
	}
	slices.Sort(out)
	return out
}
