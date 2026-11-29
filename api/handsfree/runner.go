package handsfree

import (
	"maps"
	"slices"
	"time"
)

const (
	maxStepsPerResume = 500
	maxLoopTurns      = 1000
	maxCallDepth      = 8
	maxRuns           = 64
	maxRunsPerRule    = 8
	maxWait           = 10 * time.Minute
	fadeInterval      = 50 * time.Millisecond
	maxFade           = 60 * time.Second
)

type frame struct {
	list    []*Statement
	pc      int
	repeats int
	while   *Expr
	turns   int
	called  bool
}

type hitWait struct {
	match    HitMatch
	deadline time.Time
}

type run struct {
	rule    string
	name    string
	stack   []*frame
	wake    time.Time
	waiting *hitWait
	ctx     context
	done    bool
}

type fader struct {
	target string
	part   bool
	from   float64
	to     float64
	start  time.Time
	length time.Duration
	next   time.Time
}

func (r *run) clone(list []*Statement) *run {
	locals := scopeChain{}
	for _, scope := range r.ctx.locals {
		locals = append(locals, maps.Clone(scope))
	}
	return &run{
		rule: r.rule, name: r.name, stack: []*frame{{list: list}},
		ctx: context{velocity: r.ctx.velocity, pad: r.ctx.pad, locals: locals},
	}
}

func clampDuration(d time.Duration) time.Duration {
	return max(0, min(d, maxWait))
}

func (m *Machine) millis(value float64) time.Duration {
	return clampDuration(time.Duration(value * float64(time.Millisecond)))
}

func (m *Machine) startWait(r *run, wait *Wait, now time.Time) {
	amount := AsNumber(m.eval(wait.Amount, &r.ctx, now))
	switch wait.Kind {
	case WaitMillis:
		r.wake = now.Add(m.millis(amount))
	case WaitBeats:
		r.wake = now.Add(clampDuration(time.Duration(amount * float64(m.host.Beat()))))
	case WaitBeat, WaitBar:
		boundary := WhenBeat
		fallback := m.host.Beat()
		if wait.Kind == WaitBar {
			boundary, fallback = WhenBar, 4*m.host.Beat()
		}
		d, ok := m.host.Until(boundary)
		if !ok {
			d = fallback
		}
		r.wake = now.Add(clampDuration(d))
	case WaitHit:
		waiting := &hitWait{match: *wait.Match}
		if wait.Timeout != nil {
			if limit := AsNumber(m.eval(wait.Timeout, &r.ctx, now)); limit > 0 {
				waiting.deadline = now.Add(clampDuration(time.Duration(limit * float64(time.Second))))
			}
		}
		r.waiting = waiting
	}
}

func (m *Machine) arguments(r *run, s *Statement, spec ActionSpec, now time.Time) map[string]any {
	args := map[string]any{}
	for _, arg := range spec.Args {
		var value any
		switch arg.Kind {
		case ArgNumber:
			value = arg.Number
		case ArgBool:
			value = arg.On
		default:
			value = arg.Text
		}
		if expr := s.Args[arg.Name]; expr != nil {
			got := m.eval(expr, &r.ctx, now)
			switch arg.Kind {
			case ArgNumber:
				value = AsNumber(got)
			case ArgBool:
				value = Truthy(got)
			default:
				value = AsText(got)
			}
		}
		args[arg.Name] = value
	}
	return args
}

func (m *Machine) allowAction(now time.Time) bool {
	m.recent = slices.DeleteFunc(m.recent, func(at time.Time) bool { return now.Sub(at) > time.Second })
	if len(m.recent) >= maxActionsPerSecond {
		return false
	}
	m.recent = append(m.recent, now)
	return true
}

func (m *Machine) send(call Call, now time.Time) bool {
	if !m.allowAction(now) {
		m.say(now, "bad", "Stopped every rule: more than "+AsText(float64(maxActionsPerSecond))+" actions in one second.")
		m.stopRuns(func(*run) bool { return true })
		m.faders = nil
		return false
	}
	if err := m.host.Perform(call); err != nil {
		m.say(now, "bad", call.Rule+": "+call.Label+" did not work, "+err.Error())
	}
	return true
}

func (m *Machine) startFade(r *run, spec ActionSpec, args map[string]any, now time.Time) {
	part := spec.Name == "part_fade"
	key, read := "channel", "channel_level"
	if part {
		key, read = "part", "part_level"
	}
	target := AsText(args[key])
	current, ok := m.host.Read(read, target)
	if !ok {
		m.say(now, "bad", r.name+": there is nothing to fade called "+target)
		return
	}
	length := time.Duration(AsNumber(args["seconds"]) * float64(time.Second))
	length = max(0, min(length, maxFade))
	m.faders = slices.DeleteFunc(m.faders, func(f *fader) bool { return f.target == target && f.part == part })
	m.faders = append(m.faders, &fader{
		target: target, part: part, from: AsNumber(current), to: AsNumber(args["db"]), start: now, length: length, next: now,
	})
}

func (m *Machine) stepFaders(now time.Time) {
	keep := []*fader{}
	for _, f := range m.faders {
		if now.Before(f.next) {
			keep = append(keep, f)
			continue
		}
		progress := 1.0
		if f.length > 0 {
			progress = min(1, float64(now.Sub(f.start))/float64(f.length))
		}
		level := f.from + (f.to-f.from)*progress
		action, key := "channel_level", "channel"
		if f.part {
			action, key = "part_level", "part"
		}
		err := m.host.Perform(Call{Action: action, Label: "fade", When: WhenNow, Args: map[string]any{key: f.target, "db": level}})
		if err != nil {
			m.say(now, "bad", "A fade stopped: "+err.Error())
			continue
		}
		if progress < 1 {
			f.next = now.Add(fadeInterval)
			keep = append(keep, f)
		}
	}
	m.faders = keep
}

func (m *Machine) perform(r *run, s *Statement, now time.Time) {
	spec, ok := ActionByName(s.Action)
	if !ok {
		return
	}
	args := m.arguments(r, s, spec, now)
	m.lastBlock[r.rule] = s.ID
	switch spec.Name {
	case "arm":
		m.pendingArm = &pendingArm{on: Truthy(args["on"])}
		return
	case "log":
		m.say(now, "info", r.name+": "+AsText(args["text"]))
		return
	case "channel_fade", "part_fade":
		m.startFade(r, spec, args, now)
		return
	}
	when := s.When
	if !spec.Timed {
		when = WhenNow
	}
	if !m.send(Call{Action: spec.Name, Label: spec.Label, Args: args, When: when, Rule: r.name}, now) {
		r.done = true
	}
}

func (m *Machine) assign(r *run, name string, value any) {
	if scope, ok := r.ctx.locals.find(name); ok {
		scope[name] = value
		return
	}
	if _, ok := m.variables[name]; ok || len(m.variables) < maxVariables {
		m.variables[name] = value
	}
}

func (m *Machine) callDepth(r *run) int {
	depth := 0
	for _, f := range r.stack {
		if f.called {
			depth++
		}
	}
	return depth
}

func (m *Machine) block(name string) (CustomBlock, bool) {
	at := slices.IndexFunc(m.program.Blocks, func(b CustomBlock) bool { return b.Name == name })
	if at < 0 {
		return CustomBlock{}, false
	}
	return m.program.Blocks[at], true
}

func (m *Machine) leave(r *run) {
	top := r.stack[len(r.stack)-1]
	r.stack = r.stack[:len(r.stack)-1]
	if top.called && len(r.ctx.locals) > 0 {
		r.ctx.locals = r.ctx.locals[:len(r.ctx.locals)-1]
	}
}

func (m *Machine) resume(r *run, now time.Time) {
	r.wake, r.waiting = time.Time{}, nil
	for steps := 0; !r.done; steps++ {
		if len(r.stack) == 0 {
			r.done = true
			return
		}
		if steps >= maxStepsPerResume {
			m.say(now, "bad", r.name+" ran too long without waiting, so it was stopped.")
			r.done = true
			return
		}
		top := r.stack[len(r.stack)-1]
		if top.pc >= len(top.list) {
			top.turns++
			again := top.repeats > 0
			if again {
				top.repeats--
			}
			if top.while != nil {
				again = Truthy(m.eval(top.while, &r.ctx, now))
				if again && top.turns >= maxLoopTurns {
					m.say(now, "bad", r.name+" repeated too many times, so it was stopped.")
					r.done = true
					return
				}
			}
			if again {
				top.pc = 0
				continue
			}
			m.leave(r)
			continue
		}
		s := top.list[top.pc]
		top.pc++
		switch s.Kind {
		case KindAction:
			m.perform(r, s, now)
			if m.pendingArm != nil {
				m.applyPendingArm(now)
			}
		case KindIf:
			branch := s.Else
			if Truthy(m.eval(s.Test, &r.ctx, now)) {
				branch = s.Body
			}
			if len(branch) > 0 {
				r.stack = append(r.stack, &frame{list: branch})
			}
		case KindRepeat:
			count := int(min(float64(maxLoopTurns), max(0, AsNumber(m.eval(s.Count, &r.ctx, now)))))
			if count > 0 && len(s.Body) > 0 {
				r.stack = append(r.stack, &frame{list: s.Body, repeats: count - 1})
			}
		case KindWhile:
			if len(s.Body) > 0 && Truthy(m.eval(s.Test, &r.ctx, now)) {
				r.stack = append(r.stack, &frame{list: s.Body, while: s.Test})
			}
		case KindWait:
			m.lastBlock[r.rule] = s.ID
			m.startWait(r, s.Wait, now)
			return
		case KindSet:
			m.assign(r, s.Name, m.eval(s.Value, &r.ctx, now))
		case KindChange:
			current := m.eval(&Expr{Op: "var", Name: s.Name}, &r.ctx, now)
			next := m.eval(s.Value, &r.ctx, now)
			if text, ok := current.(string); ok && !isNumber(text) {
				m.assign(r, s.Name, m.eval(&Expr{Op: "join", Args: []*Expr{{Op: "value", Value: text}, {Op: "value", Value: AsText(next)}}}, &r.ctx, now))
			} else {
				m.assign(r, s.Name, AsNumber(current)+AsNumber(next))
			}
		case KindParallel:
			for _, lane := range s.Lanes {
				if len(lane) > 0 {
					m.start(r.clone(lane), now)
				}
			}
		case KindCall:
			block, ok := m.block(s.Name)
			if !ok {
				continue
			}
			if m.callDepth(r) >= maxCallDepth {
				m.say(now, "bad", r.name+": your block "+s.Name+" calls itself too deeply.")
				r.done = true
				return
			}
			scope := map[string]any{}
			for i, name := range block.Params {
				if i < len(s.Values) {
					scope[name] = m.eval(s.Values[i], &r.ctx, now)
				}
			}
			r.ctx.locals = append(r.ctx.locals, scope)
			r.stack = append(r.stack, &frame{list: block.Body, called: true})
		case KindStop:
			switch s.Scope {
			case StopAll:
				m.stopRuns(func(*run) bool { return true })
				m.faders = nil
			case StopRule:
				id := r.rule
				m.stopRuns(func(other *run) bool { return other.rule == id })
			}
			r.done = true
			return
		}
	}
}

func (m *Machine) start(r *run, now time.Time) bool {
	m.reap()
	if len(m.runs) >= maxRuns {
		m.say(now, "bad", "Too many rules are running at once, so "+r.name+" did not start.")
		return false
	}
	m.runs = append(m.runs, r)
	m.resume(r, now)
	m.reap()
	return true
}

func (m *Machine) stopRuns(which func(*run) bool) {
	for _, r := range m.runs {
		if which(r) {
			r.done = true
		}
	}
}

func (m *Machine) reap() {
	m.runs = slices.DeleteFunc(m.runs, func(r *run) bool { return r.done })
}

func (m *Machine) running(rule string) int {
	count := 0
	for _, r := range m.runs {
		if r.rule == rule && !r.done {
			count++
		}
	}
	return count
}
