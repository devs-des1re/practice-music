package handsfree

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

type fake struct {
	calls  []string
	values map[string]any
	beat   time.Duration
	scopes map[string]bool
	fail   map[string]bool
}

func (f *fake) Perform(call Call) error {
	if f.fail[call.Action] {
		return fmt.Errorf("no song is loaded")
	}
	names := []string{}
	for name := range call.Args {
		names = append(names, name)
	}
	slices.Sort(names)
	line := call.Action
	for _, name := range names {
		line += " " + name + "=" + AsText(call.Args[name])
	}
	if call.When != WhenNow {
		line += " @" + call.When
	}
	f.calls = append(f.calls, line)
	if call.Action == "play" {
		f.values["playing"] = true
	}
	return nil
}

func (f *fake) Read(name, arg string) (any, bool) {
	if v, ok := f.values[name+" "+arg]; ok {
		return v, true
	}
	v, ok := f.values[name]
	return v, ok
}

func (f *fake) Beat() time.Duration { return f.beat }

func (f *fake) Until(string) (time.Duration, bool) { return 700 * time.Millisecond, true }

func (f *fake) PadLabel(pad string) string { return pad }

func (f *fake) InScope(s Scope) bool { return s.Kind == ScopeAll || f.scopes[s.Label] }

type rig struct {
	t    *testing.T
	host *fake
	m    *Machine
	now  time.Time
}

func newRig(t *testing.T, program string) *rig {
	t.Helper()
	parsed, err := Parse([]byte(program))
	if err != nil {
		t.Fatal(err)
	}
	host := &fake{values: map[string]any{"playing": false}, beat: 500 * time.Millisecond, scopes: map[string]bool{}, fail: map[string]bool{}}
	r := &rig{t: t, host: host, m: New(host), now: time.Unix(1000, 0)}
	r.m.Load(parsed, r.now)
	r.m.SetArmed(true, r.now)
	return r
}

func (r *rig) after(ms int) *rig {
	r.t.Helper()
	until := r.now.Add(time.Duration(ms) * time.Millisecond)
	for range 10000 {
		next, ok := r.m.NextDeadline()
		if !ok || next.After(until) {
			break
		}
		if next.Before(r.now) {
			next = r.now
		}
		r.now = next
		r.m.Advance(next)
	}
	r.now = until
	r.m.Advance(until)
	return r
}

func (r *rig) hit(pad string, velocity ...int) *rig {
	v := 90
	if len(velocity) > 0 {
		v = velocity[0]
	}
	r.m.Handle(Event{Kind: EventHit, Pad: pad, Velocity: v}, r.now)
	return r
}

func (r *rig) expect(calls ...string) {
	r.t.Helper()
	if !slices.Equal(r.host.calls, calls) {
		r.t.Fatalf("calls %q, want %q (reason %q, log %v)", r.host.calls, calls, r.reason(0), r.m.Log())
	}
	r.host.calls = nil
}

func (r *rig) reason(rule int) string { return r.m.Traces()[rule].Reason }

func rule(id, trigger, actions string, extra ...string) string {
	body := fmt.Sprintf(`{"id":%q,"name":%q,"enabled":true,"trigger":%s,"actions":%s`, id, id, trigger, actions)
	if len(extra) > 0 {
		body += "," + strings.Join(extra, ",")
	}
	return body + "}"
}

func program(rules ...string) string {
	return `{"version":1,"rules":[` + strings.Join(rules, ",") + `]}`
}

const threeKicksThenAnything = `{"type":"pattern","pattern":{"quietBefore":1000,"steps":[
	{"match":{"pads":["kick"]},"min":3,"max":3,"gap":600},
	{"match":{"except":["kick"]},"after":1000}]}}`

const play = `[{"kind":"action","action":"play","when":"bar"}]`

const notPlaying = `"condition":{"op":"not","args":[{"op":"read","name":"playing"}]}`

func TestThreeKicksThenAnythingElseStartsTheSongOnTheNextBar(t *testing.T) {
	r := newRig(t, program(rule("start", threeKicksThenAnything, play, notPlaying)))
	r.hit("kick").after(300).hit("kick").after(300).hit("kick").after(500).hit("snare")
	r.expect("play @bar")
	r.after(5000).hit("kick").after(300).hit("kick").after(300).hit("kick").after(500).hit("snare")
	r.expect()
	if !strings.Contains(r.reason(0), "condition was not true") {
		t.Fatalf("%q", r.reason(0))
	}
}

func TestEveryWayTheExampleCanMissIsExplained(t *testing.T) {
	cases := []struct {
		name string
		play func(*rig)
		why  string
	}{
		{"two kicks", func(r *rig) { r.hit("kick").after(300).hit("kick").after(300).hit("snare") }, "2 of the 3 times"},
		{"four kicks", func(r *rig) {
			r.hit("kick").after(300).hit("kick").after(300).hit("kick").after(300).hit("kick").after(300).hit("snare")
		}, "4 times in a row"},
		{"slow kicks", func(r *rig) { r.hit("kick").after(900).hit("kick").after(300).hit("kick").after(300).hit("snare") }, "because the gap before kick was 900 ms, the limit is 600 ms"},
		{"late snare", func(r *rig) { r.hit("kick").after(300).hit("kick").after(300).hit("kick").after(1400).hit("snare") }, "the gap before snare was 1.4 s, the limit is 1.0 s"},
		{"not quiet before", func(r *rig) {
			r.hit("tom1").after(400).hit("kick").after(300).hit("kick").after(300).hit("kick").after(300).hit("snare")
		}, "quiet before it, there was 400 ms"},
	}
	for _, c := range cases {
		r := newRig(t, program(rule("start", threeKicksThenAnything, play)))
		c.play(r)
		r.expect()
		if !strings.Contains(r.reason(0), c.why) {
			t.Errorf("%s: %q does not say %q", c.name, r.reason(0), c.why)
		}
	}
}

func TestProgressShowsHowFarAPatternHasGot(t *testing.T) {
	r := newRig(t, program(rule("start", threeKicksThenAnything, play)))
	r.after(2000).hit("kick")
	if got := r.m.Traces()[0]; got.Progress != 1 || got.Total != 2 {
		t.Fatalf("%+v", got)
	}
	r.after(300).hit("kick").after(300).hit("kick")
	if got := r.m.Traces()[0].Progress; got != 1 {
		t.Fatalf("%d", got)
	}
	r.after(300).hit("snare")
	r.expect("play @bar")
}

func pattern(steps string, options ...string) string {
	extra := ""
	if len(options) > 0 {
		extra = "," + strings.Join(options, ",")
	}
	return `{"type":"pattern","pattern":{"steps":[` + steps + `]` + extra + `}}`
}

const message = `[{"kind":"action","action":"message","args":{"text":{"op":"value","value":"hi"}}}]`

func TestOtherHitsAreAllowedUnlessThePatternIsStrict(t *testing.T) {
	steps := `{"match":{"pads":["kick"]},"min":2,"gap":1000},{"match":{"pads":["crash1"]},"after":1000}`
	loose := newRig(t, program(rule("a", pattern(steps), message)))
	loose.hit("kick").after(100).hit("hh").after(100).hit("kick").after(100).hit("snare").after(100).hit("crash1")
	loose.expect("message text=hi tone=info")
	strict := newRig(t, program(rule("a", pattern(steps, `"strict":true`), message)))
	strict.hit("kick").after(100).hit("hh").after(100).hit("kick").after(100).hit("crash1")
	strict.expect()
	strict.after(2000).hit("kick").after(100).hit("kick").after(100).hit("crash1")
	strict.expect("message text=hi tone=info")
}

func TestOptionalStepsMayBePlayedOrLeftOut(t *testing.T) {
	steps := `{"match":{"pads":["tom1"]}},{"match":{"pads":["tom2"]},"optional":true,"after":500},{"match":{"pads":["floor_tom"]},"after":500}`
	for _, strict := range []string{`"strict":true`, `"strict":false`} {
		r := newRig(t, program(rule("a", pattern(steps, strict), message)))
		r.hit("tom1").after(100).hit("tom2").after(100).hit("floor_tom")
		r.expect("message text=hi tone=info")
		r.after(2000).hit("tom1").after(100).hit("floor_tom")
		r.expect("message text=hi tone=info")
		r.after(2000).hit("tom2").after(100).hit("floor_tom")
		r.expect()
	}
	loose := newRig(t, program(rule("a", pattern(steps), message)))
	loose.hit("tom1").after(100).hit("ride").after(100).hit("floor_tom")
	loose.expect("message text=hi tone=info")
}

func TestHitsPlayedTogetherCountAsOneStepWithinAFlam(t *testing.T) {
	steps := `{"together":[{"pads":["kick"]},{"pads":["crash1"]}]},{"together":[{"pads":["kick"]},{"pads":["crash1"]}],"after":800}`
	r := newRig(t, program(rule("a", pattern(steps), message)))
	r.hit("crash1").after(10).hit("kick").after(400).hit("kick").after(30).hit("crash1")
	r.expect("message text=hi tone=info")
	r.after(3000).hit("kick").after(200).hit("crash1").after(400).hit("kick").hit("crash1")
	r.expect()
}

func TestVelocityAndShortestGapAndWholeLength(t *testing.T) {
	steps := `{"match":{"pads":["snare"],"minVelocity":100},"min":2,"max":2,"gap":1000,"minGap":150}`
	r := newRig(t, program(rule("a", pattern(steps, `"within":400`), message)))
	r.hit("snare", 120).after(300).hit("snare", 80)
	r.expect()
	r.after(2000).hit("snare", 120).after(60).hit("snare", 120)
	r.expect()
	r.after(2000).hit("snare", 120).after(500).hit("snare", 120)
	r.expect()
	if !strings.Contains(r.reason(0), "whole pattern took") {
		t.Fatalf("%q", r.reason(0))
	}
	r.after(2000).hit("snare", 120).after(300).hit("snare", 120)
	r.expect("message text=hi tone=info")
}

func TestTimesCanBeMeasuredInBeats(t *testing.T) {
	steps := `{"match":{"pads":["kick"]},"min":2,"gap":1.5}`
	r := newRig(t, program(rule("a", pattern(steps, `"unit":"beats"`), message)))
	r.hit("kick").after(700).hit("kick")
	r.expect("message text=hi tone=info")
	r.host.beat = 300 * time.Millisecond
	r.after(3000).hit("kick").after(700).hit("kick")
	r.expect()
}

func TestQuietAfterWaitsAndAnotherHitCancelsIt(t *testing.T) {
	r := newRig(t, program(rule("a", pattern(`{"match":{"pads":["ride_bell"]}}`, `"quietAfter":800`), message)))
	r.hit("ride_bell").after(400)
	r.expect()
	r.after(500)
	r.expect("message text=hi tone=info")
	r.hit("ride_bell").after(400).hit("snare").after(2000)
	r.expect()
	if !strings.Contains(r.reason(0), "another hit came") {
		t.Fatalf("%q", r.reason(0))
	}
}

func TestHitsAreNotCountedTwice(t *testing.T) {
	r := newRig(t, program(rule("a", pattern(`{"match":{"pads":["kick"]},"min":2,"gap":1000}`), message)))
	r.hit("kick").after(100).hit("kick").after(100).hit("kick")
	r.expect("message text=hi tone=info")
	r.after(100).hit("kick")
	r.expect("message text=hi tone=info")
}

func TestPriorityAndExclusiveRules(t *testing.T) {
	one := pattern(`{"match":{"pads":["crash1"]}}`)
	two := pattern(`{"match":{"pads":["kick"]}},{"match":{"pads":["crash1"]},"after":500}`)
	r := newRig(t, program(
		rule("single", one, `[{"kind":"action","action":"pause"}]`),
		rule("combo", two, `[{"kind":"action","action":"play"}]`, `"priority":5`, `"exclusive":true`),
	))
	r.hit("kick").after(100).hit("crash1")
	r.expect("play")
	if !strings.Contains(r.reason(0), "higher priority") {
		t.Fatalf("%q", r.reason(0))
	}
	r.after(2000).hit("crash1")
	r.expect("pause")
}

func TestArmingCooldownAndScope(t *testing.T) {
	kick := pattern(`{"match":{"pads":["kick"]}}`)
	r := newRig(t, program(
		rule("rest", kick, message, `"cooldown":1000`),
		rule("arm", pattern(`{"match":{"pads":["china"]}}`), `[{"kind":"action","action":"arm","args":{"on":{"op":"not","args":[{"op":"read","name":"armed"}]}}}]`, `"always":true`),
		rule("scoped", pattern(`{"match":{"pads":["snare"]}}`), message, `"scope":{"kind":"song","path":"/a","label":"Tom Sawyer"}`),
	))
	armed := []bool{}
	r.m.OnArm = func(on bool) { armed = append(armed, on) }
	r.hit("kick").after(500).hit("kick")
	r.expect("message text=hi tone=info")
	if !strings.Contains(r.reason(0), "resting") {
		t.Fatalf("%q", r.reason(0))
	}
	r.after(600).hit("china")
	if r.m.Armed() || !slices.Equal(armed, []bool{false}) {
		t.Fatalf("%v %v", r.m.Armed(), armed)
	}
	r.after(2000).hit("kick")
	r.expect()
	if r.reason(0) != "hands-free is not armed" {
		t.Fatalf("%q", r.reason(0))
	}
	r.after(100).hit("china")
	if !r.m.Armed() {
		t.Fatal("a rule that always listens must be able to arm again")
	}
	r.after(100).hit("snare")
	r.expect()
	if r.reason(2) != "it only works for Tom Sawyer" {
		t.Fatalf("%q", r.reason(2))
	}
	r.host.scopes["Tom Sawyer"] = true
	r.after(100).hit("snare")
	r.expect("message text=hi tone=info")
}

func TestWaitsLoopsVariablesAndYourOwnBlocks(t *testing.T) {
	source := `{"version":1,
	"variables":[{"name":"rounds","initial":0}],
	"blocks":[{"name":"say","params":["word"],"body":[{"kind":"action","action":"message","args":{"text":{"op":"join","args":[{"op":"var","name":"word"},{"op":"value","value":" "},{"op":"var","name":"rounds"}]}}}]}],
	"rules":[` + rule("a", pattern(`{"match":{"pads":["kick"]}}`), `[
		{"kind":"repeat","count":{"op":"value","value":3},"body":[
			{"kind":"change","name":"rounds","value":{"op":"value","value":1}},
			{"kind":"call","name":"say","values":[{"op":"value","value":"round"}]},
			{"kind":"wait","wait":{"kind":"beats","amount":{"op":"value","value":2}}}
		]},
		{"kind":"if","test":{"op":"ge","args":[{"op":"var","name":"rounds"},{"op":"value","value":3}]},
			"body":[{"kind":"wait","wait":{"kind":"next_bar"}},{"kind":"action","action":"play"}],
			"else":[{"kind":"action","action":"pause"}]},
		{"kind":"while","test":{"op":"lt","args":[{"op":"var","name":"rounds"},{"op":"value","value":5}]},
			"body":[{"kind":"change","name":"rounds","value":{"op":"value","value":1}},{"kind":"wait","wait":{"kind":"ms","amount":{"op":"value","value":100}}}]},
		{"kind":"action","action":"speed","args":{"percent":{"op":"mul","args":[{"op":"var","name":"rounds"},{"op":"value","value":20}]}}}
	]`) + `]}`
	r := newRig(t, source)
	r.hit("kick")
	r.expect("message text=round 1 tone=info")
	r.after(999)
	r.expect()
	r.after(2)
	r.expect("message text=round 2 tone=info")
	r.after(1000)
	r.expect("message text=round 3 tone=info")
	r.after(1000)
	r.expect()
	if !r.m.Traces()[0].Running {
		t.Fatal("it should still be waiting for the bar")
	}
	r.after(701)
	r.expect("play")
	r.after(300)
	r.expect("speed percent=100")
	if r.m.Traces()[0].Running {
		t.Fatal("it should have finished")
	}
}

func TestWaitingForAHitWithATimeLimit(t *testing.T) {
	actions := `[{"kind":"action","action":"message","args":{"text":{"op":"value","value":"hit the crash"}}},
		{"kind":"wait","wait":{"kind":"hit","match":{"pads":["crash1"]},"timeout":{"op":"value","value":3}}},
		{"kind":"action","action":"speed","args":{"percent":{"op":"read","name":"velocity"}}}]`
	r := newRig(t, program(rule("a", pattern(`{"match":{"pads":["tom1"]}}`), actions)))
	r.hit("tom1").after(500).hit("snare").after(500).hit("crash1", 77)
	r.expect("message text=hit the crash tone=info", "speed percent=77")
	r.after(2000).hit("tom1").after(4000).hit("crash1")
	r.expect("message text=hit the crash tone=info")
}

func TestStartingAgainWhileRunning(t *testing.T) {
	actions := `[{"kind":"action","action":"play"},{"kind":"wait","wait":{"kind":"ms","amount":{"op":"value","value":1000}}},{"kind":"action","action":"pause"}]`
	kick := pattern(`{"match":{"pads":["kick"]}}`)
	ignore := newRig(t, program(rule("a", kick, actions)))
	ignore.hit("kick").after(500).hit("kick").after(2000)
	ignore.expect("play", "pause")
	restart := newRig(t, program(rule("a", kick, actions, `"whenRunning":"restart"`)))
	restart.hit("kick").after(500).hit("kick").after(700)
	restart.expect("play", "play")
	restart.after(400)
	restart.expect("pause")
	again := newRig(t, program(rule("a", kick, actions, `"whenRunning":"again"`)))
	again.hit("kick").after(500).hit("kick").after(2000)
	again.expect("play", "play", "pause", "pause")
}

func TestParallelStopAndPanic(t *testing.T) {
	actions := `[{"kind":"parallel","lanes":[
		[{"kind":"wait","wait":{"kind":"ms","amount":{"op":"value","value":300}}},{"kind":"action","action":"pause"}],
		[{"kind":"wait","wait":{"kind":"ms","amount":{"op":"value","value":100}}},{"kind":"action","action":"play"}]]},
		{"kind":"action","action":"record_toggle"}]`
	r := newRig(t, program(rule("a", pattern(`{"match":{"pads":["kick"]}}`), actions)))
	r.hit("kick").after(500)
	r.expect("record_toggle", "play", "pause")
	r.hit("kick").after(150)
	r.m.Panic(r.now)
	r.after(1000)
	r.expect("record_toggle", "play")
	stop := newRig(t, program(
		rule("slow", pattern(`{"match":{"pads":["kick"]}}`), `[{"kind":"wait","wait":{"kind":"ms","amount":{"op":"value","value":500}}},{"kind":"action","action":"play"}]`),
		rule("stopper", pattern(`{"match":{"pads":["snare"]}}`), `[{"kind":"stop","scope":"all"},{"kind":"action","action":"pause"}]`),
	))
	stop.hit("kick").after(100).hit("snare").after(1000)
	stop.expect()
}

func TestRunawayRulesAreStopped(t *testing.T) {
	forever := `[{"kind":"while","test":{"op":"value","value":true},"body":[{"kind":"set","name":"x","value":{"op":"value","value":1}}]},{"kind":"action","action":"play"}]`
	r := newRig(t, program(rule("a", pattern(`{"match":{"pads":["kick"]}}`), forever)))
	r.hit("kick")
	r.expect()
	if text := fmt.Sprint(r.m.Log()); !strings.Contains(text, "ran too long without waiting") && !strings.Contains(text, "too many times") {
		t.Fatalf("%s", text)
	}
	flood := `[{"kind":"repeat","count":{"op":"value","value":200},"body":[{"kind":"action","action":"play"}]}]`
	r = newRig(t, program(rule("a", pattern(`{"match":{"pads":["kick"]}}`), flood)))
	r.hit("kick")
	if len(r.host.calls) != maxActionsPerSecond || !strings.Contains(fmt.Sprint(r.m.Log()), "more than 40 actions") {
		t.Fatalf("%d %v", len(r.host.calls), r.m.Log())
	}
	deep := `{"version":1,"blocks":[{"name":"again","body":[{"kind":"call","name":"again"}]}],"rules":[` +
		rule("a", pattern(`{"match":{"pads":["kick"]}}`), `[{"kind":"call","name":"again"}]`) + `]}`
	r = newRig(t, deep)
	r.hit("kick")
	if !strings.Contains(fmt.Sprint(r.m.Log()), "calls itself too deeply") {
		t.Fatalf("%v", r.m.Log())
	}
}

func TestAFailedActionIsReportedAndTheRuleGoesOn(t *testing.T) {
	r := newRig(t, program(rule("a", pattern(`{"match":{"pads":["kick"]}}`), `[{"kind":"action","action":"play"},{"kind":"action","action":"pause"}]`)))
	r.host.fail["play"] = true
	r.hit("kick")
	r.expect("pause")
	if !strings.Contains(fmt.Sprint(r.m.Log()), "no song is loaded") {
		t.Fatalf("%v", r.m.Log())
	}
}

func TestFadesMoveSmoothlyToTheTarget(t *testing.T) {
	r := newRig(t, program(rule("a", pattern(`{"match":{"pads":["kick"]}}`), `[{"kind":"action","action":"channel_fade","args":{"channel":{"op":"value","value":"song"},"db":{"op":"value","value":-20},"seconds":{"op":"value","value":1}}}]`)))
	r.host.values["channel_level song"] = float64(0)
	r.hit("kick").after(1200)
	calls := r.host.calls
	if len(calls) < 15 || calls[0] != "channel_level channel=song db=0" || calls[len(calls)-1] != "channel_level channel=song db=-20" {
		t.Fatalf("%d %v", len(calls), calls)
	}
}

func TestOtherWaysToStartARule(t *testing.T) {
	r := newRig(t, program(
		rule("pedal", `{"type":"pedal","number":80,"above":true}`, `[{"kind":"action","action":"message","args":{"text":{"op":"value","value":"closed"}}}]`),
		rule("choke", `{"type":"choke","match":{"pads":["crash1"]}}`, `[{"kind":"action","action":"pause"}]`),
		rule("hold", `{"type":"key","key":"F13","edge":"hold","millis":800}`, `[{"kind":"action","action":"record_toggle"}]`),
		rule("tap", `{"type":"key","key":"F13","edge":"up"}`, `[{"kind":"action","action":"play"}]`),
		rule("loop", `{"type":"transport","event":"loop"}`, `[{"kind":"action","action":"speed_by","args":{"percent":{"op":"value","value":5}}}]`),
		rule("bar", `{"type":"transport","event":"bar","number":9}`, `[{"kind":"action","action":"cue"}]`),
		rule("quiet", `{"type":"silence","millis":2000}`, `[{"kind":"action","action":"stop"}]`),
	))
	r.m.Handle(Event{Kind: EventPedal, Value: 50}, r.now)
	r.m.Handle(Event{Kind: EventPedal, Value: 100}, r.now)
	r.m.Handle(Event{Kind: EventPedal, Value: 110}, r.now)
	r.expect("message text=closed tone=info")
	r.m.Handle(Event{Kind: EventChoke, Pad: "crash2"}, r.now)
	r.m.Handle(Event{Kind: EventChoke, Pad: "crash1"}, r.now)
	r.expect("pause")
	if !slices.Equal(r.m.Keys(), []string{"F13"}) {
		t.Fatalf("%v", r.m.Keys())
	}
	r.m.Handle(Event{Kind: EventKeyDown, Name: "F13"}, r.now)
	r.after(500).m.Handle(Event{Kind: EventKeyDown, Name: "F13"}, r.now)
	r.after(500)
	r.expect("record_toggle")
	r.after(1000).m.Handle(Event{Kind: EventKeyUp, Name: "F13"}, r.now)
	r.expect("play")
	r.m.Handle(Event{Kind: EventTransport, Name: "loop"}, r.now)
	r.m.Handle(Event{Kind: EventTransport, Name: "bar", Number: 8}, r.now)
	r.m.Handle(Event{Kind: EventTransport, Name: "bar", Number: 9}, r.now)
	r.expect("speed_by percent=5", "cue sound=tick")
	r.after(5000)
	r.expect()
	r.hit("snare").after(1900)
	r.expect()
	r.after(200)
	r.expect("stop")
	r.after(9000)
	r.expect()
}

func TestTimersRunOnlyWhileArmed(t *testing.T) {
	r := newRig(t, program(rule("tick", `{"type":"timer","millis":1000}`, `[{"kind":"action","action":"cue"}]`)))
	r.after(2500)
	r.expect("cue sound=tick", "cue sound=tick")
	r.m.SetArmed(false, r.now)
	r.after(3000)
	r.expect()
}

func TestValues(t *testing.T) {
	r := newRig(t, program())
	r.host.values["song_title"] = "Tom Sawyer"
	cases := map[string]any{
		`{"op":"add","args":[{"op":"value","value":2},{"op":"value","value":"3"}]}`:                                  float64(5),
		`{"op":"div","args":[{"op":"value","value":2},{"op":"value","value":0}]}`:                                    float64(0),
		`{"op":"eq","args":[{"op":"value","value":"KICK"},{"op":"value","value":"kick "}]}`:                          true,
		`{"op":"ne","args":[{"op":"value","value":1},{"op":"value","value":"1.0"}]}`:                                 false,
		`{"op":"contains","args":[{"op":"read","name":"song_title"},{"op":"value","value":"sawyer"}]}`:               true,
		`{"op":"between","args":[{"op":"value","value":5},{"op":"value","value":1},{"op":"value","value":9}]}`:       true,
		`{"op":"pick","args":[{"op":"value","value":0},{"op":"value","value":"a"},{"op":"value","value":"b"}]}`:      "b",
		`{"op":"or","args":[{"op":"value","value":false},{"op":"value","value":""},{"op":"value","value":"x"}]}`:     true,
		`{"op":"join","args":[{"op":"value","value":"bar "},{"op":"value","value":12},{"op":"value","value":true}]}`: "bar 12true",
		`{"op":"mod","args":[{"op":"value","value":7},{"op":"value","value":4}]}`:                                    float64(3),
		`{"op":"read","name":"hits","value":"kick","args":[{"op":"value","value":5}]}`:                               float64(0),
	}
	for source, want := range cases {
		var e Expr
		if err := json.Unmarshal([]byte(source), &e); err != nil {
			t.Fatal(err)
		}
		if got := r.m.eval(&e, &context{}, r.now); got != want {
			t.Errorf("%s gave %v, want %v", source, got, want)
		}
	}
	for range 50 {
		got := AsNumber(r.m.eval(&Expr{Op: "random", Args: []*Expr{{Op: "value", Value: float64(3)}, {Op: "value", Value: float64(1)}}}, &context{}, r.now))
		if got < 1 || got > 3 || got != float64(int(got)) {
			t.Fatalf("%v", got)
		}
	}
}

func TestBadProgramsAreRefusedWithAReason(t *testing.T) {
	kick := pattern(`{"match":{"pads":["kick"]}}`)
	cases := map[string]string{
		"no steps":       program(rule("a", `{"type":"pattern","pattern":{"steps":[]}}`, `[]`)),
		"only optional":  program(rule("a", pattern(`{"match":{},"optional":true}`), `[]`)),
		"unknown action": program(rule("a", kick, `[{"kind":"action","action":"delete_everything"}]`)),
		"unknown arg":    program(rule("a", kick, `[{"kind":"action","action":"play","args":{"x":{"op":"value","value":1}}}]`)),
		"unknown op":     program(rule("a", kick, `[]`, `"condition":{"op":"exec","args":[]}`)),
		"unknown read":   program(rule("a", kick, `[]`, `"condition":{"op":"read","name":"password"}`)),
		"missing value":  program(rule("a", kick, `[]`, `"condition":{"op":"not","args":[]}`)),
		"unknown block":  program(rule("a", kick, `[{"kind":"call","name":"nope"}]`)),
		"same id":        program(rule("a", kick, `[]`), rule("a", kick, `[]`)),
		"fast timer":     program(rule("a", `{"type":"timer","millis":5}`, `[]`)),
		"no trigger":     program(rule("a", `{}`, `[]`)),
		"newer":          `{"version":9,"rules":[]}`,
		"rubbish":        `{"rules":3}`,
	}
	for name, source := range cases {
		if _, err := Parse([]byte(source)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	deep := `{"op":"value","value":1}`
	for range 40 {
		deep = `{"op":"not","args":[` + deep + `]}`
	}
	if _, err := Parse([]byte(program(rule("a", kick, `[]`, `"condition":`+deep)))); err == nil {
		t.Error("endless nesting was accepted")
	}
	if empty, err := Parse(nil); err != nil || len(empty.Rules) != 0 {
		t.Fatalf("%v", err)
	}
}

func TestNothingInTheCatalogDeletesAnything(t *testing.T) {
	seen := map[string]bool{}
	for _, spec := range Actions() {
		if seen[spec.Name] || spec.Label == "" || spec.Group == "" {
			t.Errorf("%+v", spec)
		}
		seen[spec.Name] = true
		for _, word := range []string{"delete", "remove", "reset_settings", "quit", "install", "export", "import"} {
			if strings.Contains(spec.Name, word) {
				t.Errorf("%s could destroy something", spec.Name)
			}
		}
	}
}

func take(spec ...any) []TakeHit {
	out := []TakeHit{}
	at := 0.0
	for _, item := range spec {
		switch v := item.(type) {
		case int:
			at += float64(v)
		case string:
			out = append(out, TakeHit{AtMs: at, Pad: v, Velocity: 90})
		}
	}
	return out
}

func TestAPlayedPatternBecomesARuleThatMatchesIt(t *testing.T) {
	played := take("kick", 300, "kick", 320, "kick", 500, "snare", 10, "crash1", 400, "tom1")
	suggested, ok := Suggest(played)
	if !ok || len(suggested.Steps) != 3 || suggested.Steps[0].Min != 3 || suggested.Steps[0].Max != 3 || len(suggested.Steps[1].Together) != 2 || suggested.Steps[0].Gap != 550 {
		t.Fatalf("%+v", suggested)
	}
	body, err := json.Marshal(Program{Version: 1, Rules: []Rule{{ID: "a", Name: "a", Enabled: true, Trigger: Trigger{Type: TriggerPattern, Pattern: &suggested}, Actions: []*Statement{{Kind: KindAction, Action: "play"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	host := &fake{values: map[string]any{}, beat: time.Second, scopes: map[string]bool{}, fail: map[string]bool{}}
	result := Simulate(parsed, host, played, false)
	if len(result.Actions) != 1 || result.Rules[0].Fired != 1 || result.Actions[0].AtMs != 1530 {
		t.Fatalf("%+v %+v", result.Actions, result.Rules)
	}
	slower := take("kick", 900, "kick", 320, "kick", 500, "snare", 10, "crash1", 400, "tom1")
	result = Simulate(parsed, host, slower, false)
	if len(result.Actions) != 0 || !strings.Contains(result.Rules[0].Reason, "the limit is") {
		t.Fatalf("%+v", result.Rules)
	}
	if len(host.calls) != 0 {
		t.Fatal("trying rules out must not do anything for real")
	}
	if _, ok := Suggest(nil); ok {
		t.Fatal("nothing was played")
	}
}
