package handsfree

import "slices"

const (
	ArgNumber = "number"
	ArgText   = "text"
	ArgBool   = "bool"
	ArgChoice = "choice"
)

type ArgSpec struct {
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Kind    string   `json:"kind"`
	Number  float64  `json:"number"`
	Text    string   `json:"text"`
	On      bool     `json:"on"`
	Choices []string `json:"choices"`
	Source  string   `json:"source"`
}

type ActionSpec struct {
	Name  string    `json:"name"`
	Label string    `json:"label"`
	Group string    `json:"group"`
	Timed bool      `json:"timed"`
	Args  []ArgSpec `json:"args"`
}

type ReadSpec struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
	Arg   string `json:"arg"`
}

var operators = map[string]int{
	"value": 0, "var": 0, "read": -1,
	"and": -1, "or": -1, "not": 1,
	"eq": 2, "ne": 2, "lt": 2, "gt": 2, "le": 2, "ge": 2,
	"add": 2, "sub": 2, "mul": 2, "div": 2, "mod": 2,
	"min": 2, "max": 2, "round": 1, "floor": 1, "abs": 1, "random": 2,
	"join": -1, "contains": 2, "between": 3, "pick": 3,
}

func number(name, label string, value float64) ArgSpec {
	return ArgSpec{Name: name, Label: label, Kind: ArgNumber, Number: value, Choices: []string{}}
}

func text(name, label, value string) ArgSpec {
	return ArgSpec{Name: name, Label: label, Kind: ArgText, Text: value, Choices: []string{}}
}

func onOff(name, label string, value bool) ArgSpec {
	return ArgSpec{Name: name, Label: label, Kind: ArgBool, On: value, Choices: []string{}}
}

func choice(name, label, source string, choices ...string) ArgSpec {
	first := ""
	if len(choices) > 0 {
		first = choices[0]
	}
	return ArgSpec{Name: name, Label: label, Kind: ArgChoice, Text: first, Choices: append([]string{}, choices...), Source: source}
}

var Channels = []string{"song", "click", "drums", "in1", "in2", "in3", "in4", "master"}

var PartNames = []string{"drums", "kick", "snare", "toms", "hh", "ride", "crash", "kitrest", "bass", "guitar", "piano", "vocals", "other"}

var Cues = []string{"tick", "good", "bad", "ready"}

func channelArg() ArgSpec { return choice("channel", "channel", "channels", Channels...) }

func partArg() ArgSpec { return choice("part", "part", "parts", PartNames...) }

func action(group, name, label string, args ...ArgSpec) ActionSpec {
	return ActionSpec{Name: name, Label: label, Group: group, Args: append([]ArgSpec{}, args...)}
}

func timed(spec ActionSpec) ActionSpec {
	spec.Timed = true
	return spec
}

var actionList = []ActionSpec{
	timed(action("Song", "play", "play the song")),
	timed(action("Song", "pause", "pause the song")),
	timed(action("Song", "toggle_play", "play or pause")),
	timed(action("Song", "stop", "stop and go back")),
	timed(action("Song", "restart", "go to the start")),
	timed(action("Song", "seek", "go to second", number("seconds", "second", 0))),
	timed(action("Song", "seek_by", "move by seconds", number("seconds", "seconds", -5))),
	timed(action("Song", "seek_bar", "go to bar", number("bar", "bar", 1))),
	timed(action("Song", "section", "go to section", text("name", "name or number", "1"), onOff("loop", "and loop it", true))),
	timed(action("Song", "loop_bars", "loop bars", number("from", "from bar", 1), number("to", "to bar", 4))),
	timed(action("Song", "loop_seconds", "loop seconds", number("from", "from", 0), number("to", "to", 10))),
	timed(action("Song", "loop_move", "move the loop by bars", number("bars", "bars", 4))),
	timed(action("Song", "loop", "loop on or off", onOff("on", "on", true))),
	timed(action("Song", "speed", "set speed to percent", number("percent", "percent", 100))),
	timed(action("Song", "speed_by", "change speed by percent", number("percent", "percent", 5))),
	timed(action("Song", "pitch", "set pitch in semitones", number("semitones", "semitones", 0))),
	timed(action("Song", "volume", "set song volume to percent", number("percent", "percent", 90))),
	action("Song", "count_in", "set the count-in beats", number("beats", "beats", 4)),
	action("Song", "song_click", "click with the song", onOff("on", "on", true)),
	action("Song", "next_song", "load the next song"),
	action("Song", "previous_song", "load the previous song"),
	action("Song", "load_song", "load the song titled", text("title", "title", "")),
	action("Metronome", "metronome", "metronome on or off", onOff("on", "on", true)),
	action("Metronome", "metronome_toggle", "start or stop the metronome"),
	action("Metronome", "tempo", "set tempo to BPM", number("bpm", "BPM", 100)),
	action("Metronome", "tempo_by", "change tempo by BPM", number("bpm", "BPM", 2)),
	action("Mixer", "channel_level", "set channel level", channelArg(), number("db", "dB", 0)),
	action("Mixer", "channel_change", "change channel level", channelArg(), number("db", "by dB", -3)),
	action("Mixer", "channel_fade", "fade channel", channelArg(), number("db", "to dB", -60), number("seconds", "over seconds", 2)),
	action("Mixer", "channel_mute", "mute channel", channelArg(), onOff("on", "on", true)),
	action("Mixer", "channel_solo", "solo channel", channelArg(), onOff("on", "on", true)),
	timed(action("Instruments", "part_level", "set instrument level", partArg(), number("db", "dB", 0))),
	action("Instruments", "part_fade", "fade instrument", partArg(), number("db", "to dB", -60), number("seconds", "over seconds", 2)),
	timed(action("Instruments", "part_mute", "mute instrument", partArg(), onOff("on", "on", true))),
	timed(action("Instruments", "part_solo", "solo instrument", partArg(), onOff("on", "on", true))),
	timed(action("Instruments", "no_drums", "mute every drum part")),
	timed(action("Instruments", "drums_only", "play only the drum parts")),
	timed(action("Instruments", "parts_reset", "reset instrument levels")),
	action("Session", "scene", "recall the scene", text("name", "name", "")),
	action("Session", "record", "recording on or off", onOff("on", "on", true)),
	action("Session", "record_toggle", "start or stop recording"),
	action("Feedback", "message", "show the message", text("text", "text", "Ready"), choice("tone", "style", "", "info", "good", "bad")),
	action("Feedback", "cue", "play a cue sound", choice("sound", "sound", "", Cues...)),
	action("App", "shortcut", "press the app shortcut", choice("command", "shortcut", "commands", "player.play")),
	action("App", "arm", "arm hands-free", onOff("on", "armed", true)),
	action("App", "trainer", "start or stop the drum trainer", onOff("on", "on", true)),
	action("App", "log", "write to the log", text("text", "text", "")),
}

func Actions() []ActionSpec { return slices.Clone(actionList) }

func ActionByName(name string) (ActionSpec, bool) {
	at := slices.IndexFunc(actionList, func(a ActionSpec) bool { return a.Name == name })
	if at < 0 {
		return ActionSpec{}, false
	}
	return actionList[at], true
}

var readList = []ReadSpec{
	{Name: "playing", Label: "the song is playing", Kind: ArgBool},
	{Name: "loaded", Label: "a song is loaded", Kind: ArgBool},
	{Name: "position", Label: "song position in seconds", Kind: ArgNumber},
	{Name: "bar", Label: "current bar", Kind: ArgNumber},
	{Name: "beat", Label: "current beat of the bar", Kind: ArgNumber},
	{Name: "duration", Label: "song length in seconds", Kind: ArgNumber},
	{Name: "speed", Label: "speed percent", Kind: ArgNumber},
	{Name: "song_title", Label: "song title", Kind: ArgText},
	{Name: "loop_on", Label: "the loop is on", Kind: ArgBool},
	{Name: "loop_count", Label: "times the loop has repeated", Kind: ArgNumber},
	{Name: "metronome_on", Label: "the metronome is running", Kind: ArgBool},
	{Name: "tempo", Label: "metronome BPM", Kind: ArgNumber},
	{Name: "song_tempo", Label: "song BPM", Kind: ArgNumber},
	{Name: "recording", Label: "recording", Kind: ArgBool},
	{Name: "armed", Label: "hands-free is armed", Kind: ArgBool},
	{Name: "channel_level", Label: "level of channel", Kind: ArgNumber, Arg: "channels"},
	{Name: "channel_muted", Label: "channel is muted", Kind: ArgBool, Arg: "channels"},
	{Name: "part_level", Label: "level of instrument", Kind: ArgNumber, Arg: "parts"},
	{Name: "part_muted", Label: "instrument is muted", Kind: ArgBool, Arg: "parts"},
	{Name: "velocity", Label: "velocity of the hit that started this", Kind: ArgNumber},
	{Name: "last_pad", Label: "last pad hit", Kind: ArgText},
	{Name: "since_hit", Label: "seconds since the last hit", Kind: ArgNumber},
	{Name: "hits", Label: "hits on a pad in the last seconds", Kind: ArgNumber, Arg: "pads"},
	{Name: "pedal", Label: "hi-hat pedal position", Kind: ArgNumber},
	{Name: "trainer_accuracy", Label: "trainer accuracy percent", Kind: ArgNumber},
}

func Reads() []ReadSpec { return slices.Clone(readList) }
