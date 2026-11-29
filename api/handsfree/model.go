package handsfree

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"practice-music/api/refusal"
)

const (
	FileVersion = 1

	maxRules      = 200
	maxSteps      = 32
	maxStatements = 2000
	maxDepth      = 24
	maxBlocks     = 60
	maxVariables  = 100
	maxText       = 200
	maxMillis     = 10 * 60 * 1000
	maxCount      = 64

	UnitMillis = "ms"
	UnitBeats  = "beats"

	WhenNow  = "now"
	WhenBeat = "beat"
	WhenBar  = "bar"

	ScopeAll      = "all"
	ScopeSong     = "song"
	ScopePlaylist = "playlist"

	TriggerPattern   = "pattern"
	TriggerPedal     = "pedal"
	TriggerChoke     = "choke"
	TriggerKey       = "key"
	TriggerTransport = "transport"
	TriggerSilence   = "silence"
	TriggerTimer     = "timer"

	EdgeDown = "down"
	EdgeUp   = "up"
	EdgeHold = "hold"

	KindAction   = "action"
	KindIf       = "if"
	KindRepeat   = "repeat"
	KindWhile    = "while"
	KindWait     = "wait"
	KindSet      = "set"
	KindChange   = "change"
	KindParallel = "parallel"
	KindCall     = "call"
	KindStop     = "stop"

	StopThis = "this"
	StopRule = "rule"
	StopAll  = "all"

	WaitMillis = "ms"
	WaitBeats  = "beats"
	WaitBeat   = "next_beat"
	WaitBar    = "next_bar"
	WaitHit    = "hit"
)

var TransportEvents = []string{
	"play", "pause", "load", "end", "loop", "beat", "bar", "section", "record_start", "record_stop", "armed", "disarmed",
}

type HitMatch struct {
	Pads        []string `json:"pads,omitempty"`
	Notes       []int    `json:"notes,omitempty"`
	Except      []string `json:"except,omitempty"`
	MinVelocity int      `json:"minVelocity,omitempty"`
	MaxVelocity int      `json:"maxVelocity,omitempty"`
}

type Step struct {
	Match    HitMatch   `json:"match"`
	Together []HitMatch `json:"together,omitempty"`
	Min      int        `json:"min,omitempty"`
	Max      int        `json:"max,omitempty"`
	Optional bool       `json:"optional,omitempty"`
	Gap      float64    `json:"gap,omitempty"`
	After    float64    `json:"after,omitempty"`
	MinGap   float64    `json:"minGap,omitempty"`
}

type Pattern struct {
	Steps       []Step  `json:"steps"`
	Unit        string  `json:"unit,omitempty"`
	Strict      bool    `json:"strict,omitempty"`
	QuietBefore float64 `json:"quietBefore,omitempty"`
	QuietAfter  float64 `json:"quietAfter,omitempty"`
	Within      float64 `json:"within,omitempty"`
	FlamMillis  float64 `json:"flamMillis,omitempty"`
}

type Trigger struct {
	Type    string    `json:"type"`
	Pattern *Pattern  `json:"pattern,omitempty"`
	Event   string    `json:"event,omitempty"`
	Number  float64   `json:"number,omitempty"`
	Name    string    `json:"name,omitempty"`
	Key     string    `json:"key,omitempty"`
	Edge    string    `json:"edge,omitempty"`
	Millis  float64   `json:"millis,omitempty"`
	Above   bool      `json:"above,omitempty"`
	Match   *HitMatch `json:"match,omitempty"`
}

type Expr struct {
	Op    string  `json:"op"`
	Args  []*Expr `json:"args,omitempty"`
	Value any     `json:"value,omitempty"`
	Name  string  `json:"name,omitempty"`
}

type Wait struct {
	Kind    string    `json:"kind"`
	Amount  *Expr     `json:"amount,omitempty"`
	Match   *HitMatch `json:"match,omitempty"`
	Timeout *Expr     `json:"timeout,omitempty"`
}

type Statement struct {
	Kind   string           `json:"kind"`
	ID     string           `json:"id,omitempty"`
	Action string           `json:"action,omitempty"`
	Args   map[string]*Expr `json:"args,omitempty"`
	When   string           `json:"when,omitempty"`
	Test   *Expr            `json:"test,omitempty"`
	Body   []*Statement     `json:"body,omitempty"`
	Else   []*Statement     `json:"else,omitempty"`
	Count  *Expr            `json:"count,omitempty"`
	Wait   *Wait            `json:"wait,omitempty"`
	Name   string           `json:"name,omitempty"`
	Value  *Expr            `json:"value,omitempty"`
	Lanes  [][]*Statement   `json:"lanes,omitempty"`
	Values []*Expr          `json:"values,omitempty"`
	Scope  string           `json:"scope,omitempty"`
}

type Scope struct {
	Kind       string `json:"kind"`
	Path       string `json:"path,omitempty"`
	Label      string `json:"label,omitempty"`
	PlaylistID int64  `json:"playlistId,omitempty"`
}

type Rule struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Enabled     bool         `json:"enabled"`
	Always      bool         `json:"always,omitempty"`
	Priority    int          `json:"priority,omitempty"`
	Exclusive   bool         `json:"exclusive,omitempty"`
	Cooldown    float64      `json:"cooldown,omitempty"`
	Scope       Scope        `json:"scope"`
	Trigger     Trigger      `json:"trigger"`
	Condition   *Expr        `json:"condition,omitempty"`
	Actions     []*Statement `json:"actions"`
	WhenRunning string       `json:"whenRunning,omitempty"`
}

type CustomBlock struct {
	Name   string       `json:"name"`
	Params []string     `json:"params,omitempty"`
	Body   []*Statement `json:"body"`
}

type Variable struct {
	Name    string `json:"name"`
	Initial any    `json:"initial"`
}

type Program struct {
	Version   int           `json:"version"`
	Rules     []Rule        `json:"rules"`
	Blocks    []CustomBlock `json:"blocks,omitempty"`
	Variables []Variable    `json:"variables,omitempty"`
}

func Parse(data []byte) (Program, error) {
	var program Program
	if len(strings.TrimSpace(string(data))) == 0 {
		return Program{Version: FileVersion, Rules: []Rule{}}, nil
	}
	if err := json.Unmarshal(data, &program); err != nil {
		return Program{}, refusal.New("those rules could not be read")
	}
	if err := Check(&program); err != nil {
		return Program{}, err
	}
	return program, nil
}

type checker struct {
	statements int
	blocks     map[string]int
	variables  map[string]bool
}

func clip(text string) string {
	return bounded(strings.TrimSpace(text))
}

func bounded(text string) string {
	if utf8.RuneCountInString(text) > maxText {
		return string([]rune(text)[:maxText])
	}
	return text
}

func validMillis(values ...float64) bool {
	for _, v := range values {
		if v < 0 || v > maxMillis || v != v {
			return false
		}
	}
	return true
}

func checkMatch(m *HitMatch) error {
	if m.MinVelocity < 0 || m.MinVelocity > 127 || m.MaxVelocity < 0 || m.MaxVelocity > 127 {
		return fmt.Errorf("a velocity must be between 0 and 127")
	}
	if m.MaxVelocity > 0 && m.MaxVelocity < m.MinVelocity {
		return fmt.Errorf("the softest velocity is above the hardest")
	}
	if len(m.Pads) > 32 || len(m.Notes) > 32 || len(m.Except) > 32 {
		return fmt.Errorf("a hit lists too many pads or notes")
	}
	for _, note := range m.Notes {
		if note < 0 || note > 127 {
			return fmt.Errorf("a MIDI note must be between 0 and 127")
		}
	}
	return nil
}

func checkPattern(p *Pattern) error {
	if p == nil || len(p.Steps) == 0 {
		return fmt.Errorf("a drum pattern needs at least one step")
	}
	if len(p.Steps) > maxSteps {
		return fmt.Errorf("a drum pattern can have %d steps at most", maxSteps)
	}
	if p.Unit != UnitBeats {
		p.Unit = UnitMillis
	}
	if !validMillis(p.QuietBefore, p.QuietAfter, p.Within, p.FlamMillis) {
		return fmt.Errorf("a pattern time is not usable")
	}
	required := 0
	for i := range p.Steps {
		step := &p.Steps[i]
		if err := checkMatch(&step.Match); err != nil {
			return err
		}
		if len(step.Together) > 8 {
			return fmt.Errorf("at most 8 hits can be played together")
		}
		for j := range step.Together {
			if err := checkMatch(&step.Together[j]); err != nil {
				return err
			}
		}
		step.Min = max(1, min(step.Min, maxCount))
		if step.Max < 0 || step.Max > maxCount || (step.Max > 0 && step.Max < step.Min) {
			return fmt.Errorf("step %d asks for at most fewer hits than at least", i+1)
		}
		if len(step.Together) > 0 {
			step.Min, step.Max = 1, 1
		}
		if !validMillis(step.Gap, step.After, step.MinGap) {
			return fmt.Errorf("a step time is not usable")
		}
		if !step.Optional {
			required++
		}
	}
	if required == 0 {
		return fmt.Errorf("a pattern needs at least one step that is not optional")
	}
	if p.Steps[len(p.Steps)-1].Optional {
		return fmt.Errorf("the last step of a pattern cannot be optional")
	}
	return nil
}

func checkTrigger(t *Trigger) error {
	switch t.Type {
	case TriggerPattern:
		return checkPattern(t.Pattern)
	case TriggerPedal:
		if t.Number < 0 || t.Number > 127 {
			return fmt.Errorf("the pedal position must be between 0 and 127")
		}
	case TriggerChoke:
		if t.Match == nil {
			t.Match = &HitMatch{}
		}
		return checkMatch(t.Match)
	case TriggerKey:
		t.Key = clip(t.Key)
		if t.Key == "" {
			return fmt.Errorf("choose a key")
		}
		if t.Edge != EdgeUp && t.Edge != EdgeHold {
			t.Edge = EdgeDown
		}
		if !validMillis(t.Millis) || (t.Edge == EdgeHold && t.Millis < 100) {
			return fmt.Errorf("holding a key needs a time of at least 100 ms")
		}
	case TriggerTransport:
		if !slices.Contains(TransportEvents, t.Event) {
			return fmt.Errorf("there is no event called %q", t.Event)
		}
		t.Name = clip(t.Name)
	case TriggerSilence, TriggerTimer:
		if !validMillis(t.Millis) || t.Millis < 200 {
			return fmt.Errorf("the time must be at least 200 ms")
		}
	default:
		return fmt.Errorf("a rule needs something to start it")
	}
	return nil
}

func (c *checker) expr(e *Expr, depth int) error {
	if e == nil {
		return nil
	}
	if depth > maxDepth {
		return fmt.Errorf("a value is nested too deeply")
	}
	spec, ok := operators[e.Op]
	if !ok {
		return fmt.Errorf("there is no operation called %q", e.Op)
	}
	if spec >= 0 && len(e.Args) != spec {
		return fmt.Errorf("%s needs %d values", e.Op, spec)
	}
	if len(e.Args) > 32 {
		return fmt.Errorf("a value has too many parts")
	}
	switch e.Op {
	case "value":
		switch v := e.Value.(type) {
		case float64, bool:
		case string:
			e.Value = bounded(v)
		case nil:
			e.Value = float64(0)
		default:
			return fmt.Errorf("a plain value must be a number, text or true or false")
		}
	case "var":
		if e.Name == "" {
			return fmt.Errorf("a variable needs a name")
		}
	case "read":
		if !slices.ContainsFunc(Reads(), func(r ReadSpec) bool { return r.Name == e.Name }) {
			return fmt.Errorf("there is nothing called %q to read", e.Name)
		}
	}
	for _, arg := range e.Args {
		if arg == nil {
			return fmt.Errorf("%s is missing a value", e.Op)
		}
		if err := c.expr(arg, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func (c *checker) list(list []*Statement, depth int) error {
	if depth > maxDepth {
		return fmt.Errorf("blocks are nested too deeply")
	}
	for _, statement := range list {
		if statement == nil {
			return fmt.Errorf("a block is empty")
		}
		c.statements++
		if c.statements > maxStatements {
			return fmt.Errorf("the rules have more than %d blocks", maxStatements)
		}
		if err := c.statement(statement, depth); err != nil {
			return err
		}
	}
	return nil
}

func (c *checker) statement(s *Statement, depth int) error {
	exprs := []*Expr{s.Test, s.Count, s.Value}
	for _, value := range s.Values {
		exprs = append(exprs, value)
	}
	for _, e := range exprs {
		if err := c.expr(e, depth+1); err != nil {
			return err
		}
	}
	switch s.Kind {
	case KindAction:
		spec, ok := ActionByName(s.Action)
		if !ok {
			return fmt.Errorf("there is no action called %q", s.Action)
		}
		for name, value := range s.Args {
			if !slices.ContainsFunc(spec.Args, func(a ArgSpec) bool { return a.Name == name }) {
				return fmt.Errorf("%s has no setting called %q", spec.Label, name)
			}
			if err := c.expr(value, depth+1); err != nil {
				return err
			}
		}
		if s.When != WhenBeat && s.When != WhenBar {
			s.When = WhenNow
		}
	case KindIf:
		if s.Test == nil {
			return fmt.Errorf("an if block needs a test")
		}
		if err := c.list(s.Body, depth+1); err != nil {
			return err
		}
		return c.list(s.Else, depth+1)
	case KindRepeat:
		if s.Count == nil {
			return fmt.Errorf("a repeat block needs a number")
		}
		return c.list(s.Body, depth+1)
	case KindWhile:
		if s.Test == nil {
			return fmt.Errorf("a repeat while block needs a test")
		}
		return c.list(s.Body, depth+1)
	case KindWait:
		if s.Wait == nil {
			return fmt.Errorf("a wait block needs to know what to wait for")
		}
		switch s.Wait.Kind {
		case WaitMillis, WaitBeats:
			if s.Wait.Amount == nil {
				return fmt.Errorf("a wait block needs an amount")
			}
		case WaitBeat, WaitBar:
		case WaitHit:
			if s.Wait.Match == nil {
				s.Wait.Match = &HitMatch{}
			}
			if err := checkMatch(s.Wait.Match); err != nil {
				return err
			}
		default:
			return fmt.Errorf("there is no wait called %q", s.Wait.Kind)
		}
		if err := c.expr(s.Wait.Amount, depth+1); err != nil {
			return err
		}
		return c.expr(s.Wait.Timeout, depth+1)
	case KindSet, KindChange:
		if s.Name == "" || s.Value == nil {
			return fmt.Errorf("a variable block needs a name and a value")
		}
	case KindParallel:
		if len(s.Lanes) > 8 {
			return fmt.Errorf("at most 8 things can run side by side")
		}
		for _, lane := range s.Lanes {
			if err := c.list(lane, depth+1); err != nil {
				return err
			}
		}
	case KindCall:
		want, ok := c.blocks[s.Name]
		if !ok {
			return fmt.Errorf("there is no block of your own called %q", s.Name)
		}
		if len(s.Values) != want {
			return fmt.Errorf("%q needs %d values", s.Name, want)
		}
	case KindStop:
		if s.Scope != StopRule && s.Scope != StopAll {
			s.Scope = StopThis
		}
	default:
		return fmt.Errorf("there is no block called %q", s.Kind)
	}
	return nil
}

func Check(program *Program) error {
	if program.Version > FileVersion {
		return refusal.New("those rules were made by a newer version of PracticeMusic")
	}
	program.Version = FileVersion
	if program.Rules == nil {
		program.Rules = []Rule{}
	}
	if len(program.Rules) > maxRules || len(program.Blocks) > maxBlocks || len(program.Variables) > maxVariables {
		return refusal.New("there are too many rules, blocks or variables")
	}
	c := &checker{blocks: map[string]int{}, variables: map[string]bool{}}
	for i := range program.Blocks {
		block := &program.Blocks[i]
		block.Name = clip(block.Name)
		if block.Name == "" || len(block.Params) > 8 {
			return refusal.New("each of your own blocks needs a name and at most 8 inputs")
		}
		if _, taken := c.blocks[block.Name]; taken {
			return refusal.Errorf("two of your own blocks are called %q", block.Name)
		}
		c.blocks[block.Name] = len(block.Params)
	}
	for i := range program.Blocks {
		if err := c.list(program.Blocks[i].Body, 1); err != nil {
			return refusal.Errorf("in your block %q: %w", program.Blocks[i].Name, err)
		}
	}
	for i := range program.Variables {
		variable := &program.Variables[i]
		variable.Name = clip(variable.Name)
		if variable.Name == "" || c.variables[variable.Name] {
			return refusal.New("each variable needs its own name")
		}
		c.variables[variable.Name] = true
		switch variable.Initial.(type) {
		case float64, bool, string:
		default:
			variable.Initial = float64(0)
		}
	}
	ids := map[string]bool{}
	for i := range program.Rules {
		rule := &program.Rules[i]
		rule.Name = clip(rule.Name)
		if rule.Name == "" {
			rule.Name = fmt.Sprintf("Rule %d", i+1)
		}
		if rule.ID == "" || ids[rule.ID] || len(rule.ID) > 64 {
			return refusal.Errorf("the rule %q does not have its own id", rule.Name)
		}
		ids[rule.ID] = true
		if rule.Scope.Kind != ScopeSong && rule.Scope.Kind != ScopePlaylist {
			rule.Scope = Scope{Kind: ScopeAll}
		}
		rule.Priority = max(-100, min(rule.Priority, 100))
		if !validMillis(rule.Cooldown) {
			return refusal.Errorf("the rest time of %q is not usable", rule.Name)
		}
		if rule.WhenRunning != "restart" && rule.WhenRunning != "again" {
			rule.WhenRunning = "ignore"
		}
		if err := checkTrigger(&rule.Trigger); err != nil {
			return refusal.Errorf("in %q: %w", rule.Name, err)
		}
		if err := c.expr(rule.Condition, 1); err != nil {
			return refusal.Errorf("in %q: %w", rule.Name, err)
		}
		if rule.Actions == nil {
			rule.Actions = []*Statement{}
		}
		if err := c.list(rule.Actions, 1); err != nil {
			return refusal.Errorf("in %q: %w", rule.Name, err)
		}
	}
	return nil
}
