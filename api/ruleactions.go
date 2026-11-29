package api

import (
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"practice-music/api/engine"
	"practice-music/api/handsfree"
	"practice-music/api/library"
	"practice-music/api/logger"
	"practice-music/api/mixer"
	"practice-music/api/refusal"
	"practice-music/api/stems"
)

const (
	scheduleLead    = 25.0
	playlistCache   = 2 * time.Second
	defaultBeat     = 500 * time.Millisecond
	mixerRefreshGap = 100 * time.Millisecond
	metronomeStale  = 5 * time.Second
)

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

type beatClock struct {
	mu      sync.Mutex
	at      time.Time
	beat    int
	waiters []beatWaiter
}

type beatWaiter struct {
	bar  bool
	done chan struct{}
}

var metronomeBeats beatClock

func (c *beatClock) note(beat int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at, c.beat = time.Now(), beat
	c.waiters = slices.DeleteFunc(c.waiters, func(w beatWaiter) bool {
		if w.bar && beat != 0 {
			return false
		}
		close(w.done)
		return true
	})
}

func (c *beatClock) wait(bar bool, limit time.Duration) {
	done := make(chan struct{})
	c.mu.Lock()
	c.waiters = append(c.waiters, beatWaiter{bar: bar, done: done})
	c.mu.Unlock()
	select {
	case <-done:
	case <-time.After(limit):
	}
}

func (c *beatClock) since() (time.Duration, int, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.at.IsZero() || time.Since(c.at) > metronomeStale {
		return 0, 0, false
	}
	return time.Since(c.at), c.beat, true
}

func metronomeRunning() bool {
	return AudioStream.Get().Running && AudioStream.Get().Metronome.Running
}

func metronomeBeat() time.Duration {
	bpm := GetMetronome().Bpm
	if bpm <= 0 {
		return defaultBeat
	}
	return time.Duration(60 / bpm * float64(time.Second))
}

func songPosition() (float64, PlayerState) {
	playerMu.Lock()
	st, at := ps, positionAt
	playerMu.Unlock()
	position := st.PositionMs
	if st.Playing && !at.IsZero() {
		position += min(200, float64(time.Since(at).Milliseconds())) * st.Speed
		if st.Loop.Enabled && position >= st.Loop.EndMs {
			position = st.Loop.StartMs + (position - st.Loop.EndMs)
		}
	}
	return position, st
}

func barStartMs(grid library.Grid, bar int) (float64, bool) {
	if grid.Bpm <= 0 || grid.BeatsPerBar <= 0 {
		return 0, false
	}
	beat := 60000 / grid.Bpm
	return grid.OffsetMs + float64(grid.Downbeat)*beat + float64(bar-1)*float64(grid.BeatsPerBar)*beat, true
}

func barAndBeatAt(grid library.Grid, ms float64) (int, int, bool) {
	if grid.Bpm <= 0 || grid.BeatsPerBar <= 0 {
		return 0, 0, false
	}
	beat := 60000 / grid.Bpm
	k := floorInt((ms - grid.OffsetMs) / beat)
	from := k - grid.Downbeat
	per := grid.BeatsPerBar
	bar := floorInt(float64(from) / float64(per))
	inBar := ((from % per) + per) % per
	return bar + 1, inBar + 1, true
}

func floorInt(v float64) int {
	n := int(v)
	if float64(n) > v {
		n--
	}
	return n
}

func nextBoundaryMs(grid library.Grid, position float64, boundary string) (float64, bool) {
	if grid.Bpm <= 0 {
		return 0, false
	}
	beat := 60000 / grid.Bpm
	unit, origin := beat, grid.OffsetMs
	if boundary == handsfree.WhenBar {
		per := max(1, grid.BeatsPerBar)
		unit, origin = beat*float64(per), grid.OffsetMs+float64(grid.Downbeat)*beat
	}
	steps := floorInt((position-origin)/unit) + 1
	return origin + float64(steps)*unit, true
}

type ruleHost struct {
	hub     *ruleHub
	pretend bool

	mu        sync.Mutex
	listedAt  time.Time
	listed    int64
	listSongs map[int64]bool
}

func (h *ruleHost) Perform(call handsfree.Call) error {
	if h.pretend {
		return nil
	}
	select {
	case h.hub.actions <- call:
		return nil
	default:
		return errors.New("too many actions are waiting")
	}
}

func (h *ruleHost) PadLabel(pad string) string {
	if pad == "" {
		return "an unnamed pad"
	}
	for _, choice := range padChoices() {
		if choice.ID == pad {
			return choice.Label
		}
	}
	return pad
}

func (h *ruleHost) Beat() time.Duration {
	_, st := songPosition()
	if st.Playing && st.Grid.Bpm > 0 && st.Speed > 0 {
		return time.Duration(60 / (st.Grid.Bpm * st.Speed) * float64(time.Second))
	}
	if metronomeRunning() {
		return metronomeBeat()
	}
	if st.Loaded && st.Grid.Bpm > 0 && st.Speed > 0 {
		return time.Duration(60 / (st.Grid.Bpm * st.Speed) * float64(time.Second))
	}
	return defaultBeat
}

func (h *ruleHost) Until(boundary string) (time.Duration, bool) {
	position, st := songPosition()
	if st.Playing && st.Speed > 0 {
		if target, ok := nextBoundaryMs(st.Grid, position, boundary); ok {
			return time.Duration((target - position) / st.Speed * float64(time.Millisecond)), true
		}
	}
	if since, beat, ok := metronomeBeats.since(); ok && metronomeRunning() {
		length := metronomeBeat()
		left := length - since%length
		if boundary == handsfree.WhenBar {
			per := max(1, GetMetronome().BeatsPerBar)
			left += time.Duration((per-1-beat%per+per)%per) * length
		}
		return left, true
	}
	return 0, false
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func (h *ruleHost) InScope(scope handsfree.Scope) bool {
	if scope.Kind == handsfree.ScopeAll {
		return true
	}
	st := playerSnapshot()
	if !st.Loaded {
		return false
	}
	if scope.Kind == handsfree.ScopeSong {
		return samePath(st.Path, scope.Path)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.listed != scope.PlaylistID || time.Since(h.listedAt) > playlistCache {
		h.listed, h.listedAt, h.listSongs = scope.PlaylistID, time.Now(), map[int64]bool{}
		if lib != nil {
			songs, err := lib.List(library.Query{PlaylistID: scope.PlaylistID})
			if err != nil {
				logger.Warnf("a playlist for a rule could not be read: %v", err)
			}
			for _, song := range songs {
				h.listSongs[song.ID] = true
			}
		}
	}
	return h.listSongs[st.SongID]
}

func channelIndex(name string) (int, bool) {
	switch name {
	case "song":
		return mixer.StripSong, true
	case "click":
		return mixer.StripClick, true
	case "drums":
		return mixer.StripDrums, true
	case "in1", "in2", "in3", "in4":
		return mixer.StripInput0 + int(name[2]-'1'), true
	}
	return 0, false
}

func partChannel(name string) (stems.Channel, int, SongInstruments, bool) {
	song := InstrumentStream.Get().Song
	at := slices.Index(song.Parts, name)
	if !song.Active || at < 0 || at >= len(song.Mix) {
		return stems.Channel{}, at, song, false
	}
	return song.Mix[at], at, song, true
}

func (h *ruleHost) Read(name, arg string) (any, bool) {
	position, st := songPosition()
	switch name {
	case "playing":
		return st.Playing, true
	case "loaded":
		return st.Loaded, true
	case "position":
		return position / 1000, true
	case "bar", "beat":
		bar, beat, _ := barAndBeatAt(st.Grid, position)
		if name == "bar" {
			return float64(bar), true
		}
		return float64(beat), true
	case "duration":
		return st.DurationMs / 1000, true
	case "speed":
		return st.Speed * 100, true
	case "song_title":
		return st.Title, true
	case "loop_on":
		return st.Loop.Enabled, true
	case "loop_count":
		return float64(st.Loops), true
	case "metronome_on":
		return metronomeRunning(), true
	case "tempo":
		return GetMetronome().Bpm, true
	case "song_tempo":
		return st.Grid.Bpm, true
	case "recording":
		return RecordingStream.Get().Active, true
	case "trainer_accuracy":
		return trainerAccuracy(), true
	case "channel_level", "channel_muted":
		board := GetMixer()
		if arg == "master" {
			if name == "channel_level" {
				return board.Master.Main, true
			}
			return false, true
		}
		index, ok := channelIndex(arg)
		if !ok || index >= len(board.Strips) {
			return nil, false
		}
		if name == "channel_level" {
			return board.Strips[index].Gain, true
		}
		return board.Strips[index].Mute, true
	case "part_level", "part_muted":
		channel, _, _, ok := partChannel(arg)
		if !ok {
			return nil, false
		}
		if name == "part_level" {
			return channel.DB, true
		}
		return channel.Mute, true
	}
	return nil, false
}

var (
	mixerRefreshMu      sync.Mutex
	mixerRefreshPending bool
)

func refreshMixerScreens() {
	mixerRefreshMu.Lock()
	defer mixerRefreshMu.Unlock()
	if mixerRefreshPending {
		return
	}
	mixerRefreshPending = true
	time.AfterFunc(mixerRefreshGap, func() {
		mixerRefreshMu.Lock()
		mixerRefreshPending = false
		mixerRefreshMu.Unlock()
		SessionEpoch.Update(func(n int) int { return n + 1 })
	})
}

func changeChannel(name string, change func(*mixer.Strip), master func(*mixer.Master) bool) error {
	defer refreshMixerScreens()
	board := GetMixer()
	if name == "master" {
		next := board.Master
		if master == nil || !master(&next) {
			return refusal.New("the master channel only has a level")
		}
		_, err := SetMixerMaster(next)
		return err
	}
	index, ok := channelIndex(name)
	if !ok || index >= len(board.Strips) {
		return refusal.Errorf("there is no channel called %s", name)
	}
	strip := board.Strips[index]
	change(&strip)
	_, err := SetMixerStrip(index, strip)
	return err
}

type timing struct {
	atMs   *float64
	target float64
}

func scheduleFor(when string) (timing, bool) {
	if when != handsfree.WhenBeat && when != handsfree.WhenBar {
		return timing{}, false
	}
	position, st := songPosition()
	if st.Playing {
		if target, ok := nextBoundaryMs(st.Grid, position+scheduleLead*st.Speed, when); ok {
			if st.Loop.Enabled && target > st.Loop.EndMs && position < st.Loop.EndMs {
				target = st.Loop.EndMs
			}
			return timing{atMs: &target, target: target}, true
		}
	}
	if metronomeRunning() {
		metronomeBeats.wait(when == handsfree.WhenBar, 20*time.Second)
	}
	return timing{}, false
}

func requireSong() (PlayerState, error) {
	st := playerSnapshot()
	if !st.Loaded {
		return st, refusal.New("no song is loaded")
	}
	return st, nil
}

func scheduled(control engine.PlayerControl, at timing) error {
	control.AtMs = at.atMs
	return playerControl(control)
}

func seekControl(st PlayerState, ms float64) engine.PlayerControl {
	ms = max(0, min(ms, st.DurationMs))
	control := engine.PlayerControl{SeekMs: &ms}
	if leavesLoop(st.Loop, ms) {
		control.Loop = &engine.LoopParams{StartMs: st.Loop.StartMs, EndMs: st.Loop.EndMs}
		playerUpdate(func(p *PlayerState) { p.Loop.Enabled = false })
	}
	return control
}

func loopTo(st PlayerState, startMs, endMs float64, at timing, jump bool) error {
	startMs, endMs = max(0, startMs), min(endMs, st.DurationMs)
	if endMs <= startMs {
		return refusal.New("the loop must end after it starts")
	}
	control := engine.PlayerControl{Loop: &engine.LoopParams{StartMs: startMs, EndMs: endMs, Enabled: true}}
	position, _ := songPosition()
	if jump || position < startMs || position >= endMs {
		control.SeekMs = &startMs
	}
	if err := scheduled(control, at); err != nil {
		return err
	}
	playerUpdate(func(p *PlayerState) { p.Loop = LoopRegion{StartMs: startMs, EndMs: endMs, Enabled: true} })
	return nil
}

func goToSection(st PlayerState, wanted string, loop bool, at timing) error {
	sections, err := lib.Sections(st.SongID)
	if err != nil {
		return err
	}
	index := slices.IndexFunc(sections, func(s library.Section) bool { return strings.EqualFold(s.Name, strings.TrimSpace(wanted)) })
	if index < 0 {
		if number, nerr := strconv.Atoi(strings.TrimSpace(wanted)); nerr == nil && number >= 1 && number <= len(sections) {
			index = number - 1
		}
	}
	if index < 0 {
		return refusal.Errorf("this song has no section called %s", wanted)
	}
	section := sections[index]
	if loop {
		return loopTo(st, section.StartMs, section.EndMs, at, true)
	}
	return scheduled(seekControl(st, section.StartMs), at)
}

func setParts(at timing, change func(parts []string, mix []stems.Channel)) error {
	song := InstrumentStream.Get().Song
	if !song.Active || len(song.Mix) == 0 {
		return refusal.New("this song has no separated instruments")
	}
	mix := slices.Clone(song.Mix)
	change(song.Parts, mix)
	clean := stems.CleanMix(mix, len(song.Parts))
	if at.atMs == nil {
		return SetInstrumentMix(song.SongID, clean)
	}
	if err := scheduled(engine.PlayerControl{Stems: engineMix(clean)}, at); err != nil {
		return err
	}
	instrumentUpdate(func(s *InstrumentState) {
		if s.Song.SongID == song.SongID {
			s.Song.Mix = clean
		}
	})
	_, cache := instrumentParts()
	return cache.SaveMix(playerSnapshot().Path, song.Parts, clean)
}

func onePart(name string, at timing, change func(*stems.Channel)) error {
	if _, _, _, ok := partChannel(name); !ok {
		return refusal.Errorf("this song has no %s part", name)
	}
	return setParts(at, func(parts []string, mix []stems.Channel) {
		if i := slices.Index(parts, name); i >= 0 {
			change(&mix[i])
		}
	})
}

func drumPartName(name string) bool {
	return name == stems.DrumsPart || slices.Contains(stems.KitNames, name)
}

func songNamed(title string) (int64, error) {
	title = strings.TrimSpace(title)
	if lib == nil || title == "" {
		return 0, refusal.New("no song has that title")
	}
	songs, err := lib.List(library.Query{Text: title, Sort: "title"})
	if err != nil {
		return 0, err
	}
	for _, song := range songs {
		if strings.EqualFold(song.Title, title) {
			return song.ID, nil
		}
	}
	if len(songs) > 0 {
		return songs[0].ID, nil
	}
	return 0, refusal.Errorf("no song is called %s", title)
}

func performRuleAction(call handsfree.Call) error {
	boot()
	num := func(name string) float64 { return handsfree.AsNumber(call.Args[name]) }
	text := func(name string) string { return handsfree.AsText(call.Args[name]) }
	on := func(name string) bool { return handsfree.Truthy(call.Args[name]) }
	switch call.Action {
	case "message":
		rules.addFeedback("message", text("text"), text("tone"))
		return nil
	case "cue":
		rules.addFeedback("cue", text("sound"), "")
		return nil
	case "shortcut":
		rules.addFeedback("shortcut", text("command"), "")
		return nil
	case "next_song", "previous_song":
		command := "player.next"
		if call.Action == "previous_song" {
			command = "player.previous"
		}
		rules.addFeedback("shortcut", command, "")
		return nil
	case "trainer":
		return trainerSwitch(on("on"))
	}
	at, _ := scheduleFor(call.When)
	switch call.Action {
	case "play", "pause", "toggle_play":
		st, err := requireSong()
		if err != nil {
			return err
		}
		action := call.Action
		if action == "toggle_play" {
			action = "play"
			if st.Playing {
				action = "pause"
			}
		}
		return scheduled(engine.PlayerControl{Action: action}, at)
	case "stop":
		st, err := requireSong()
		if err != nil {
			return err
		}
		back := 0.0
		if st.Loop.Enabled {
			back = st.Loop.StartMs
		}
		if err := scheduled(engine.PlayerControl{Action: "pause"}, at); err != nil {
			return err
		}
		return scheduled(engine.PlayerControl{SeekMs: &back}, at)
	case "restart", "seek", "seek_by", "seek_bar":
		st, err := requireSong()
		if err != nil {
			return err
		}
		target := 0.0
		switch call.Action {
		case "seek":
			target = num("seconds") * 1000
		case "seek_by":
			position, _ := songPosition()
			if at.atMs != nil {
				position = at.target
			}
			target = position + num("seconds")*1000
		case "seek_bar":
			start, ok := barStartMs(st.Grid, int(num("bar")))
			if !ok {
				return refusal.New("this song has no beat grid yet")
			}
			target = start
		}
		return scheduled(seekControl(st, target), at)
	case "section":
		st, err := requireSong()
		if err != nil {
			return err
		}
		return goToSection(st, text("name"), on("loop"), at)
	case "loop_bars", "loop_seconds", "loop_move", "loop":
		st, err := requireSong()
		if err != nil {
			return err
		}
		switch call.Action {
		case "loop_seconds":
			return loopTo(st, num("from")*1000, num("to")*1000, at, false)
		case "loop_bars":
			start, ok := barStartMs(st.Grid, int(num("from")))
			end, _ := barStartMs(st.Grid, int(num("to"))+1)
			if !ok {
				return refusal.New("this song has no beat grid yet")
			}
			return loopTo(st, start, end, at, false)
		case "loop_move":
			first, ok := barStartMs(st.Grid, 1)
			second, _ := barStartMs(st.Grid, 2)
			if !ok || !st.Loop.Enabled {
				return refusal.New("there is no loop to move, or no beat grid")
			}
			shift := num("bars") * (second - first)
			return loopTo(st, st.Loop.StartMs+shift, st.Loop.EndMs+shift, at, true)
		}
		loop := st.Loop
		if on("on") && loop.EndMs <= loop.StartMs {
			return refusal.New("choose a loop first")
		}
		if err := scheduled(engine.PlayerControl{Loop: &engine.LoopParams{StartMs: loop.StartMs, EndMs: loop.EndMs, Enabled: on("on")}}, at); err != nil {
			return err
		}
		playerUpdate(func(p *PlayerState) { p.Loop.Enabled = on("on") })
		return nil
	case "speed", "speed_by":
		st := playerSnapshot()
		speed := num("percent") / 100
		if call.Action == "speed_by" {
			speed = st.Speed + num("percent")/100
		}
		speed = max(0.25, min(2, speed))
		if at.atMs == nil {
			return PlayerSetSpeed(speed)
		}
		if err := scheduled(engine.PlayerControl{Speed: &speed}, at); err != nil {
			return err
		}
		playerUpdate(func(p *PlayerState) { p.Speed = speed })
		return nil
	case "pitch":
		pitch := max(-12, min(12, num("semitones")))
		if at.atMs == nil {
			return PlayerSetPitch(pitch)
		}
		if err := scheduled(engine.PlayerControl{Pitch: &pitch}, at); err != nil {
			return err
		}
		playerUpdate(func(p *PlayerState) { p.Pitch = pitch })
		return nil
	case "volume":
		volume := max(0, min(150, num("percent"))) / 100
		if at.atMs == nil {
			return PlayerSetVolume(volume)
		}
		if err := scheduled(engine.PlayerControl{Volume: &volume}, at); err != nil {
			return err
		}
		playerUpdate(func(p *PlayerState) { p.Volume = volume })
		return nil
	case "count_in":
		return PlayerSetCountIn(int(max(0, min(16, num("beats")))))
	case "song_click":
		return PlayerSetClick(on("on"))
	case "load_song":
		id, err := songNamed(text("title"))
		if err != nil {
			return err
		}
		_, err = PlayerOpen(id)
		return err
	case "metronome", "metronome_toggle":
		want := on("on")
		if call.Action == "metronome_toggle" {
			want = !metronomeRunning()
		}
		if err := ensureAudio(); err != nil {
			return err
		}
		var err error
		if want {
			_, err = MetronomeStart()
		} else {
			_, err = MetronomeStop()
		}
		return err
	case "tempo", "tempo_by":
		setup := GetMetronome()
		if call.Action == "tempo" {
			setup.Bpm = num("bpm")
		} else {
			setup.Bpm += num("bpm")
		}
		_, err := SetMetronomeState(setup)
		return err
	case "channel_level", "channel_change":
		db := num("db")
		return changeChannel(text("channel"), func(s *mixer.Strip) {
			if call.Action == "channel_change" {
				s.Gain += db
			} else {
				s.Gain = db
			}
		}, func(m *mixer.Master) bool {
			if call.Action == "channel_change" {
				m.Main += db
			} else {
				m.Main = db
			}
			return true
		})
	case "channel_mute":
		return changeChannel(text("channel"), func(s *mixer.Strip) { s.Mute = on("on") }, nil)
	case "channel_solo":
		return changeChannel(text("channel"), func(s *mixer.Strip) { s.Solo = on("on") }, nil)
	case "part_level":
		return onePart(text("part"), at, func(c *stems.Channel) { c.DB = num("db") })
	case "part_mute":
		return onePart(text("part"), at, func(c *stems.Channel) { c.Mute = on("on") })
	case "part_solo":
		return onePart(text("part"), at, func(c *stems.Channel) { c.Solo = on("on") })
	case "no_drums", "drums_only", "parts_reset":
		return setParts(at, func(parts []string, mix []stems.Channel) {
			for i := range mix {
				drum := drumPartName(parts[i])
				switch call.Action {
				case "no_drums":
					mix[i].Mute, mix[i].Solo = drum, false
				case "drums_only":
					mix[i].Mute, mix[i].Solo = false, drum
				default:
					mix[i] = stems.Channel{}
				}
			}
		})
	case "scene":
		scenes, err := Scenes()
		if err != nil {
			return err
		}
		for _, scene := range scenes {
			if strings.EqualFold(scene.Name, strings.TrimSpace(text("name"))) {
				_, err := RecallScene(scene.ID)
				return err
			}
		}
		return refusal.Errorf("there is no scene called %s", text("name"))
	case "record", "record_toggle":
		active := RecordingStream.Get().Active
		want := on("on")
		if call.Action == "record_toggle" {
			want = !active
		}
		if want == active {
			return nil
		}
		var err error
		if want {
			_, err = StartRecording()
		} else {
			_, err = StopRecording()
		}
		return err
	}
	return refusal.Errorf("%s is not something PracticeMusic can do", call.Action)
}
