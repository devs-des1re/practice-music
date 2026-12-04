package separation

import (
	"slices"
	"strconv"

	"practice-music/api/refusal"
	"practice-music/api/stems"
)

const (
	EngineAuto    = "auto"
	EngineFast    = "fast"
	EngineBuiltin = "builtin"
	EngineCloud   = "cloud"

	DeviceAuto      = "auto"
	DeviceProcessor = "cpu"

	fastModel   = "fast:six"
	vocalSuffix = "+vocals"
)

type Options struct {
	Drums  bool   `json:"drums"`
	Vocals bool   `json:"vocals"`
	Engine string `json:"engine"`
	Device string `json:"device"`
}

func Clean(o Options) Options {
	if o.Engine != EngineFast && o.Engine != EngineBuiltin && o.Engine != EngineCloud {
		o.Engine = EngineAuto
	}
	if o.Device != DeviceProcessor {
		o.Device = DeviceAuto
	}
	return o
}

type Tools struct {
	Program      string
	Runtime      string
	SixModel     string
	DrumModel    string
	VocalModel   string
	BuiltinModel string
	BuiltinID    string
	Cloud        bool
}

func (t Tools) Fast() bool { return t.Runtime != "" && t.SixModel != "" }

func (t Tools) Builtin() bool { return t.BuiltinModel != "" }

func (t Tools) CanSplitDrums() bool { return t.Runtime != "" && t.DrumModel != "" }

func (t Tools) CanCleanVocals() bool { return t.Fast() && t.VocalModel != "" }

type Plan struct {
	Engine    string
	Model     string
	DrumsOnly bool
	Options   Options
}

func hasCleanVocals(model string) bool {
	return len(model) >= len(vocalSuffix) && model[len(model)-len(vocalSuffix):] == vocalSuffix
}

func Satisfied(entry stems.Entry, o Options) bool {
	if o.Drums && !stems.HasKit(entry.Parts) {
		return false
	}
	return !o.Vocals || hasCleanVocals(entry.Model)
}

func pickEngine(tools Tools, o Options) string {
	if o.Engine != EngineAuto {
		return o.Engine
	}
	switch {
	case tools.Cloud:
		return EngineCloud
	case tools.Fast():
		return EngineFast
	}
	return EngineBuiltin
}

func Local(o Options, tools Tools) Options {
	o = Clean(o)
	if o.Engine == EngineCloud || o.Engine == EngineAuto {
		o.Engine = EngineBuiltin
		if tools.Fast() {
			o.Engine = EngineFast
		}
	}
	return o
}

func Choose(tools Tools, o Options, entry stems.Entry, separated bool) (Plan, error) {
	o = Clean(o)
	if separated && Satisfied(entry, o) {
		return Plan{}, refusal.New("this song is already split that way. Remove its instruments to split it again")
	}
	engine := pickEngine(tools, o)
	cloud := engine == EngineCloud
	if cloud && !tools.Cloud {
		return Plan{}, refusal.New("set up Modal in Settings, under Cloud separation, before choosing the cloud")
	}
	if o.Drums && !cloud && !tools.CanSplitDrums() {
		return Plan{}, refusal.New("splitting the drums needs the fast separation engine and the drum split model from Settings, under Packages")
	}
	if separated && o.Drums && !stems.HasKit(entry.Parts) && (!o.Vocals || hasCleanVocals(entry.Model)) {
		if slices.Contains(entry.Parts, stems.DrumsPart) {
			drums := EngineFast
			if cloud {
				drums = EngineCloud
			}
			return Plan{Engine: drums, Model: entry.Model, DrumsOnly: true, Options: o}, nil
		}
	}
	if o.Vocals && separated && stems.HasKit(entry.Parts) {
		o.Drums = true
		if !cloud && !tools.CanSplitDrums() {
			return Plan{}, refusal.New("this song has split drums, so the drum split model is needed to split it again")
		}
	}
	switch {
	case cloud:
	case engine == EngineFast && !tools.Fast():
		return Plan{}, refusal.New("install the fast separation engine and its six instrument model in Settings, under Packages")
	case engine == EngineBuiltin && (o.Drums || o.Vocals):
		return Plan{}, refusal.New("splitting drums or cleaner vocals needs the fast separation engine")
	case engine == EngineBuiltin && !tools.Builtin():
		return Plan{}, refusal.New("install a separation engine and model in Settings, under Packages")
	case o.Vocals && !tools.CanCleanVocals():
		return Plan{}, refusal.New("cleaner vocals needs the better vocals model from Settings, under Packages")
	}
	model := tools.BuiltinID
	if engine == EngineFast || cloud {
		model = fastModel
		if o.Vocals {
			model += vocalSuffix
		}
	}
	return Plan{Engine: engine, Model: model, Options: o}, nil
}

type Run struct {
	Input   string
	Out     string
	FirstMs int64
}

func Arguments(tools Tools, plan Plan, run Run) []string {
	if plan.Engine == EngineBuiltin {
		return []string{
			"separate", "--model", tools.BuiltinModel, "--input", run.Input, "--out", run.Out,
			"--stop-with-parent", "yes",
		}
	}
	args := []string{"split", "--runtime", tools.Runtime, "--input", run.Input, "--out", run.Out}
	if plan.DrumsOnly {
		args = append(args, "--from-drums", "yes", "--drums", tools.DrumModel)
	} else {
		args = append(args, "--six", tools.SixModel)
		if plan.Options.Vocals {
			args = append(args, "--vocals", tools.VocalModel)
		}
		if plan.Options.Drums {
			args = append(args, "--drums", tools.DrumModel)
		}
	}
	return append(args,
		"--device", plan.Options.Device,
		"--first-ms", strconv.FormatInt(max(0, run.FirstMs), 10),
		"--stop-with-parent", "yes",
	)
}

func MergedParts(before, made []string) []string {
	out := slices.Clone(before)
	for _, name := range made {
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}
