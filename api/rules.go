package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kratejs/krate/packages/native/krate"

	"practice-music/api/engine"
	"practice-music/api/handsfree"
	"practice-music/api/logger"
	"practice-music/api/persist"
	"practice-music/api/refusal"
)

const (
	rulesPublishPause = 100 * time.Millisecond
	maxFeedbackKept   = 20
	maxRulesBytes     = 2 << 20
	takeQuietEnds     = 4 * time.Second
)

type RuleFeedback struct {
	Seq  uint64 `json:"seq"`
	Kind string `json:"kind"`
	Text string `json:"text"`
	Tone string `json:"tone"`
}

type HandsFreeState struct {
	Armed     bool                  `json:"armed"`
	Rules     []handsfree.RuleTrace `json:"rules"`
	Log       []handsfree.LogLine   `json:"log"`
	Keys      []string              `json:"keys"`
	Feedback  []RuleFeedback        `json:"feedback"`
	Recording bool                  `json:"recording"`
	Recorded  []handsfree.TakeHit   `json:"recorded"`
	Revision  int                   `json:"revision"`
	Problem   string                `json:"problem"`
}

type PadChoice struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type NamedChoice struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type HandsFreeCatalog struct {
	Actions    []handsfree.ActionSpec `json:"actions"`
	Reads      []handsfree.ReadSpec   `json:"reads"`
	Events     []string               `json:"events"`
	Channels   []string               `json:"channels"`
	Parts      []string               `json:"parts"`
	Pads       []PadChoice            `json:"pads"`
	Playlists  []NamedChoice          `json:"playlists"`
	SongPath   string                 `json:"songPath"`
	SongTitle  string                 `json:"songTitle"`
	Operations []string               `json:"operations"`
}

type HandsFreeDocument struct {
	Program   string           `json:"program"`
	Workspace string           `json:"workspace"`
	Catalog   HandsFreeCatalog `json:"catalog"`
	Notice    string           `json:"notice"`
}

type HandsFreeTake struct {
	Hits    []handsfree.TakeHit `json:"hits"`
	Pattern string              `json:"pattern"`
}

type storedRules struct {
	Armed     bool            `json:"armed"`
	Program   json.RawMessage `json:"program,omitempty"`
	Workspace json.RawMessage `json:"workspace,omitempty"`
}

func emptyHandsFree() HandsFreeState {
	return HandsFreeState{Rules: []handsfree.RuleTrace{}, Log: []handsfree.LogLine{}, Keys: []string{}, Feedback: []RuleFeedback{}, Recorded: []handsfree.TakeHit{}}
}

var HandsFreeStream = krate.NewSignal(emptyHandsFree())

type ruleHub struct {
	commands chan func(*handsfree.Machine)
	actions  chan handsfree.Call

	mu        sync.Mutex
	path      string
	stored    storedRules
	notice    string
	feedback  []RuleFeedback
	sequence  uint64
	revision  int
	recording bool
	take      []handsfree.TakeHit
	takeStart time.Time
}

var rules *ruleHub

func loadRules(dir string) {
	hub := &ruleHub{
		commands: make(chan func(*handsfree.Machine), 512),
		actions:  make(chan handsfree.Call, 256),
		path:     filepath.Join(dir, "handsfree.json"),
	}
	var stored storedRules
	if found, err := persist.Load(hub.path, &stored); err != nil {
		hub.notice = "The saved hands-free rules could not be read, so none are loaded. The file was left as it is."
		logger.Warnf("hands-free rules were not loaded: %v", err)
	} else if found {
		hub.stored = stored
	}
	program, err := handsfree.Parse(hub.stored.Program)
	if err != nil {
		hub.notice = "The saved hands-free rules are not usable: " + err.Error()
		logger.Warnf("%s", hub.notice)
		program = handsfree.Program{Version: handsfree.FileVersion, Rules: []handsfree.Rule{}}
	}
	rules = hub
	machine := handsfree.New(&ruleHost{hub: hub})
	machine.OnArm = func(on bool) { hub.rememberArmed(on) }
	machine.Load(program, time.Now())
	if hub.stored.Armed {
		machine.SetArmed(true, time.Now())
	}
	go hub.performActions()
	go hub.run(machine)
}

func (h *ruleHub) run(machine *handsfree.Machine) {
	var last time.Time
	dirty := true
	for {
		wait := time.Hour
		if next, ok := machine.NextDeadline(); ok {
			wait = max(time.Millisecond, time.Until(next))
		}
		if dirty {
			wait = min(wait, max(time.Millisecond, rulesPublishPause-time.Since(last)))
		}
		timer := time.NewTimer(wait)
		select {
		case command := <-h.commands:
			command(machine)
			dirty = true
		case <-timer.C:
			if next, ok := machine.NextDeadline(); ok && !next.After(time.Now()) {
				machine.Advance(time.Now())
				dirty = true
			}
		}
		timer.Stop()
		if dirty && time.Since(last) >= rulesPublishPause {
			h.publish(machine)
			last, dirty = time.Now(), false
		}
	}
}

func (h *ruleHub) publish(machine *handsfree.Machine) {
	h.mu.Lock()
	defer h.mu.Unlock()
	state := HandsFreeState{
		Armed: machine.Armed(), Rules: machine.Traces(), Log: machine.Log(), Keys: machine.Keys(),
		Feedback: append([]RuleFeedback{}, h.feedback...), Recording: h.recording,
		Recorded: append([]handsfree.TakeHit{}, h.take...), Revision: h.revision, Problem: h.notice,
	}
	HandsFreeStream.Set(state)
}

func (h *ruleHub) send(command func(*handsfree.Machine)) {
	select {
	case h.commands <- command:
	default:
		logger.Warnf("hands-free is busy, an event was dropped")
	}
}

func (h *ruleHub) ask(command func(*handsfree.Machine)) {
	done := make(chan struct{})
	h.commands <- func(m *handsfree.Machine) {
		defer close(done)
		command(m)
	}
	<-done
}

func (h *ruleHub) performActions() {
	for call := range h.actions {
		if err := performRuleAction(call); err != nil {
			text := call.Rule + ": " + call.Label + " did not work, " + err.Error()
			if call.Rule == "" {
				text = call.Label + " did not work, " + err.Error()
			}
			h.send(func(m *handsfree.Machine) { m.Report(time.Now(), "bad", text) })
		}
	}
}

func (h *ruleHub) addFeedback(kind, text, tone string) {
	h.mu.Lock()
	h.sequence++
	h.feedback = append(h.feedback, RuleFeedback{Seq: h.sequence, Kind: kind, Text: text, Tone: tone})
	if len(h.feedback) > maxFeedbackKept {
		h.feedback = slices.Clone(h.feedback[len(h.feedback)-maxFeedbackKept:])
	}
	h.mu.Unlock()
	h.send(func(*handsfree.Machine) {})
}

func (h *ruleHub) saveLocked() error {
	return persist.Save(h.path, h.stored)
}

func (h *ruleHub) rememberArmed(on bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.stored.Armed = on
	if err := h.saveLocked(); err != nil {
		logger.Warnf("the armed switch was not saved: %v", err)
	}
}

func ruleEvent(event handsfree.Event) {
	hub := rules
	if hub == nil {
		return
	}
	at := time.Now()
	hub.send(func(m *handsfree.Machine) { m.Handle(event, at) })
}

func ruleTransport(name string, number float64, detail string) {
	ruleEvent(handsfree.Event{Kind: handsfree.EventTransport, Name: name, Number: number, Detail: detail})
}

func padForNote(note int) string {
	settings := drumSnapshot()
	for _, pad := range settings.Pads {
		if slices.Contains(pad.Notes, note) {
			return pad.ID
		}
	}
	return ""
}

func ruleMidi(frame engine.MidiFrame) {
	event := handsfree.Event{Note: frame.Note, Velocity: frame.Value, Value: frame.Value}
	switch frame.Kind {
	case "hit":
		event.Kind, event.Pad = handsfree.EventHit, padForNote(frame.Note)
		recordHit(event)
		trainerHit(event.Pad, frame.Time)
	case "grab":
		event.Kind, event.Pad = handsfree.EventChoke, padForNote(frame.Note)
	case "pedal":
		event.Kind = handsfree.EventPedal
	default:
		return
	}
	ruleEvent(event)
}

func recordHit(event handsfree.Event) {
	hub := rules
	if hub == nil {
		return
	}
	hub.mu.Lock()
	defer hub.mu.Unlock()
	if !hub.recording {
		return
	}
	now := time.Now()
	if len(hub.take) == 0 {
		hub.takeStart = now
	}
	if len(hub.take) < 500 {
		hub.take = append(hub.take, handsfree.TakeHit{
			AtMs: float64(now.Sub(hub.takeStart).Milliseconds()), Pad: event.Pad, Note: event.Note, Velocity: event.Velocity,
		})
	}
	hub.send(func(*handsfree.Machine) {})
}

func padChoices() []PadChoice {
	out := []PadChoice{}
	for _, pad := range drumSnapshot().Pads {
		out = append(out, PadChoice{ID: pad.ID, Label: pad.Label})
	}
	return out
}

func ruleCatalog() HandsFreeCatalog {
	catalog := HandsFreeCatalog{
		Actions: handsfree.Actions(), Reads: handsfree.Reads(), Events: slices.Clone(handsfree.TransportEvents),
		Channels: slices.Clone(handsfree.Channels), Parts: slices.Clone(handsfree.PartNames), Pads: padChoices(),
		Playlists: []NamedChoice{}, Operations: []string{},
	}
	if lib != nil {
		if lists, err := lib.Playlists(); err == nil {
			for _, list := range lists {
				catalog.Playlists = append(catalog.Playlists, NamedChoice{ID: itoa(list.ID), Label: list.Name})
			}
		}
	}
	if st := playerSnapshot(); st.Loaded {
		catalog.SongPath, catalog.SongTitle = st.Path, st.Title
	}
	return catalog
}

func HandsFreeGet() (HandsFreeDocument, error) {
	boot()
	if rules == nil {
		return HandsFreeDocument{}, refusal.New("hands-free is not ready")
	}
	rules.mu.Lock()
	stored, notice := rules.stored, rules.notice
	rules.mu.Unlock()
	rules.send(func(*handsfree.Machine) {})
	return HandsFreeDocument{
		Program: string(stored.Program), Workspace: string(stored.Workspace), Catalog: ruleCatalog(), Notice: notice,
	}, nil
}

func HandsFreeSave(program, workspace string) error {
	boot()
	if len(program) > maxRulesBytes || len(workspace) > maxRulesBytes {
		return refusal.New("the rules are too large to save")
	}
	if workspace != "" && !json.Valid([]byte(workspace)) {
		return refusal.New("the blocks could not be saved")
	}
	parsed, err := handsfree.Parse([]byte(program))
	if err != nil {
		return err
	}
	rules.mu.Lock()
	rules.stored.Program = json.RawMessage(program)
	rules.stored.Workspace = json.RawMessage(workspace)
	if program == "" {
		rules.stored.Program = nil
	}
	if workspace == "" {
		rules.stored.Workspace = nil
	}
	rules.notice = ""
	rules.revision++
	err = rules.saveLocked()
	rules.mu.Unlock()
	if err != nil {
		return err
	}
	rules.ask(func(m *handsfree.Machine) {
		armed := m.Armed()
		m.Load(parsed, time.Now())
		if armed {
			m.Report(time.Now(), "info", "Rules saved.")
		}
	})
	logger.Infof("hands-free rules saved, %d rules", len(parsed.Rules))
	return nil
}

func HandsFreeCheck(program string) error {
	if len(program) > maxRulesBytes {
		return refusal.New("the rules are too large")
	}
	_, err := handsfree.Parse([]byte(program))
	return err
}

func HandsFreeSetArmed(on bool) {
	boot()
	if rules == nil {
		return
	}
	rules.rememberArmed(on)
	rules.ask(func(m *handsfree.Machine) { m.SetArmed(on, time.Now()) })
}

func HandsFreePanic() {
	boot()
	if rules == nil {
		return
	}
	rules.ask(func(m *handsfree.Machine) { m.Panic(time.Now()) })
}

func HandsFreeClearLog() {
	boot()
	if rules == nil {
		return
	}
	rules.ask(func(m *handsfree.Machine) { m.ClearLog() })
}

func HandsFreeKey(chord string, down bool) {
	boot()
	if chord = strings.TrimSpace(chord); chord == "" || len(chord) > 40 {
		return
	}
	kind := handsfree.EventKeyUp
	if down {
		kind = handsfree.EventKeyDown
	}
	ruleEvent(handsfree.Event{Kind: kind, Name: chord})
}

func HandsFreeTestHit(pad string, velocity int) {
	boot()
	event := handsfree.Event{Kind: handsfree.EventHit, Pad: pad, Velocity: min(127, max(1, velocity))}
	recordHit(event)
	trainerTestPad(pad)
	ruleEvent(event)
}

func HandsFreeRecord(on bool) HandsFreeTake {
	boot()
	if rules == nil {
		return HandsFreeTake{Hits: []handsfree.TakeHit{}}
	}
	rules.mu.Lock()
	if on {
		rules.take = []handsfree.TakeHit{}
	}
	rules.recording = on
	hits := append([]handsfree.TakeHit{}, rules.take...)
	rules.mu.Unlock()
	rules.send(func(*handsfree.Machine) {})
	out := HandsFreeTake{Hits: hits}
	if !on {
		if pattern, ok := handsfree.Suggest(hits); ok {
			if data, err := json.Marshal(pattern); err == nil {
				out.Pattern = string(data)
			}
		}
	}
	return out
}

func HandsFreeSimulate(program string, hits []handsfree.TakeHit, playing bool) (string, error) {
	boot()
	parsed, err := handsfree.Parse([]byte(program))
	if err != nil {
		return "", err
	}
	if len(hits) == 0 {
		return "", refusal.New("record some playing first")
	}
	result := handsfree.Simulate(parsed, &ruleHost{hub: rules, pretend: true}, hits, playing)
	data, err := json.Marshal(result)
	return string(data), err
}

func HandsFreeExport(path string) error {
	boot()
	path = strings.TrimSpace(path)
	if path == "" || !filepath.IsAbs(path) {
		return refusal.New("choose where to save the rules")
	}
	if !strings.EqualFold(filepath.Ext(path), ".json") {
		path += ".json"
	}
	rules.mu.Lock()
	stored := rules.stored
	rules.mu.Unlock()
	stored.Armed = false
	data, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func readRulesFile(path string) (string, string, error) {
	info, err := os.Stat(path)
	if err != nil || info.Size() > 2*maxRulesBytes {
		return "", "", refusal.New("that rules file cannot be opened")
	}
	var stored storedRules
	if found, err := persist.Load(path, &stored); err != nil || !found || len(stored.Program) == 0 {
		return "", "", refusal.New("that file does not hold PracticeMusic rules")
	}
	if _, err := handsfree.Parse(stored.Program); err != nil {
		return "", "", err
	}
	return string(stored.Program), string(stored.Workspace), nil
}

func HandsFreeImport(path string) error {
	boot()
	program, workspace, err := readRulesFile(strings.TrimSpace(path))
	if err != nil {
		return err
	}
	return HandsFreeSave(program, workspace)
}

func rulesForBackup() json.RawMessage {
	if rules == nil {
		return nil
	}
	rules.mu.Lock()
	defer rules.mu.Unlock()
	if len(rules.stored.Program) == 0 {
		return nil
	}
	data, err := json.Marshal(storedRules{Program: rules.stored.Program, Workspace: rules.stored.Workspace})
	if err != nil {
		return nil
	}
	return data
}

func restoreRules(data json.RawMessage) error {
	var stored storedRules
	if err := json.Unmarshal(data, &stored); err != nil {
		return refusal.New("the hands-free rules in that backup are damaged")
	}
	return HandsFreeSave(string(stored.Program), string(stored.Workspace))
}
