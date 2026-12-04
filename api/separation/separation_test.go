package separation

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"practice-music/api/stems"
)

var everything = Tools{
	Program: "pm-engine", Runtime: "/rt", SixModel: "/six.gguf", DrumModel: "/drum.gguf",
	VocalModel: "/vocal.gguf", BuiltinModel: "/b.onnx", BuiltinID: "builtin-digest",
}

var withKit = append(slices.Clone(stems.Names), stems.KitNames...)

func TestTheFastEngineIsPreferredAndTheBuiltInOneIsTheFallback(t *testing.T) {
	plan, err := Choose(everything, Options{}, stems.Entry{}, false)
	if err != nil || plan.Engine != EngineFast || plan.Model != "fast:six" || plan.Options.Device != DeviceAuto {
		t.Fatalf("%+v %v", plan, err)
	}
	only := Tools{BuiltinModel: "/b.onnx", BuiltinID: "builtin-digest"}
	plan, err = Choose(only, Options{}, stems.Entry{}, false)
	if err != nil || plan.Engine != EngineBuiltin || plan.Model != "builtin-digest" {
		t.Fatalf("%+v %v", plan, err)
	}
	if _, err := Choose(Tools{}, Options{}, stems.Entry{}, false); err == nil {
		t.Fatal("with nothing installed there is nothing to run")
	}
	plan, err = Choose(everything, Options{Engine: EngineBuiltin}, stems.Entry{}, false)
	if err != nil || plan.Engine != EngineBuiltin {
		t.Fatalf("%+v %v", plan, err)
	}
}

func TestExtrasNeedTheirPackages(t *testing.T) {
	cases := []struct {
		tools   Tools
		options Options
		want    string
	}{
		{Tools{Runtime: "/rt", SixModel: "/six"}, Options{Drums: true}, "drum split model"},
		{Tools{Runtime: "/rt", SixModel: "/six"}, Options{Vocals: true}, "better vocals model"},
		{everything, Options{Drums: true, Engine: EngineBuiltin}, "fast separation engine"},
		{Tools{BuiltinModel: "/b"}, Options{Engine: EngineFast}, "six instrument model"},
		{Tools{Runtime: "/rt"}, Options{}, "under Packages"},
	}
	for _, c := range cases {
		if _, err := Choose(c.tools, c.options, stems.Entry{}, false); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v", c.options, err)
		}
	}
}

func TestAddingTheDrumKitOnlySplitsTheDrums(t *testing.T) {
	done := stems.Entry{Model: "builtin-digest", Parts: slices.Clone(stems.Names)}
	plan, err := Choose(everything, Options{Drums: true}, done, true)
	if err != nil || !plan.DrumsOnly || plan.Model != "builtin-digest" {
		t.Fatalf("%+v %v", plan, err)
	}
	plan, err = Choose(everything, Options{Drums: true, Vocals: true}, done, true)
	if err != nil || plan.DrumsOnly || plan.Model != "fast:six+vocals" {
		t.Fatalf("%+v %v", plan, err)
	}
	if _, err := Choose(everything, Options{}, done, true); err == nil || !strings.Contains(err.Error(), "already split") {
		t.Fatalf("%v", err)
	}
	kit := stems.Entry{Model: "fast:six", Parts: withKit}
	plan, err = Choose(everything, Options{Vocals: true}, kit, true)
	if err != nil || plan.DrumsOnly || !plan.Options.Drums {
		t.Fatalf("cleaner vocals later must keep the split drums: %+v %v", plan, err)
	}
	if !Satisfied(stems.Entry{Model: "fast:six+vocals", Parts: withKit}, Options{Drums: true, Vocals: true}) {
		t.Fatal("already satisfied")
	}
}

func TestTheCloudIsUsedOnlyWhenItIsSetUp(t *testing.T) {
	cloud := Tools{Cloud: true}
	plan, err := Choose(cloud, Options{Drums: true, Vocals: true}, stems.Entry{}, false)
	if err != nil || plan.Engine != EngineCloud || plan.Model != "fast:six+vocals" {
		t.Fatalf("the cloud needs no local packages: %+v %v", plan, err)
	}
	withCloud := everything
	withCloud.Cloud = true
	if plan, _ := Choose(withCloud, Options{}, stems.Entry{}, false); plan.Engine != EngineCloud {
		t.Fatalf("automatic prefers the cloud once it is set up: %+v", plan)
	}
	if plan, _ := Choose(withCloud, Options{Engine: EngineFast}, stems.Entry{}, false); plan.Engine != EngineFast {
		t.Fatalf("a chosen local engine stays local: %+v", plan)
	}
	if _, err := Choose(everything, Options{Engine: EngineCloud}, stems.Entry{}, false); err == nil || !strings.Contains(err.Error(), "Cloud separation") {
		t.Fatalf("the cloud cannot be used before it is set up: %v", err)
	}
	done := stems.Entry{Model: "fast:six", Parts: slices.Clone(stems.Names)}
	plan, err = Choose(cloud, Options{Drums: true}, done, true)
	if err != nil || plan.Engine != EngineCloud || !plan.DrumsOnly {
		t.Fatalf("%+v %v", plan, err)
	}
	if got := Local(Options{Engine: EngineCloud, Drums: true}, everything); got.Engine != EngineFast || !got.Drums {
		t.Fatalf("falling back keeps the choices and runs here: %+v", got)
	}
	if got := Local(Options{}, Tools{BuiltinModel: "/b"}); got.Engine != EngineBuiltin {
		t.Fatalf("%+v", got)
	}
}

func TestTheEngineGetsExactlyWhatTheChoicesNeed(t *testing.T) {
	plan, _ := Choose(everything, Options{Drums: true, Vocals: true, Device: DeviceProcessor}, stems.Entry{}, false)
	got := strings.Join(Arguments(everything, plan, Run{Input: "/song.mp3", Out: "/out", FirstMs: 61500}), " ")
	want := "split --runtime /rt --input /song.mp3 --out /out --six /six.gguf --vocals /vocal.gguf --drums /drum.gguf --device cpu --first-ms 61500 --stop-with-parent yes"
	if got != want {
		t.Fatalf("%s", got)
	}
	drums := Plan{Engine: EngineFast, DrumsOnly: true, Options: Clean(Options{Drums: true})}
	got = strings.Join(Arguments(everything, drums, Run{Input: "/drums.wav", Out: "/out", FirstMs: -4}), " ")
	if got != "split --runtime /rt --input /drums.wav --out /out --from-drums yes --drums /drum.gguf --device auto --first-ms 0 --stop-with-parent yes" {
		t.Fatalf("%s", got)
	}
	builtin := Plan{Engine: EngineBuiltin}
	got = strings.Join(Arguments(everything, builtin, Run{Input: "/s", Out: "/o"}), " ")
	if got != "separate --model /b.onnx --input /s --out /o --stop-with-parent yes" {
		t.Fatalf("%s", got)
	}
}

func TestTheQueueKeepsOrderAndSurvivesARestart(t *testing.T) {
	q := Queue{}
	for _, id := range []int64{1, 2, 3} {
		q.Add(Queued{SongID: id}, false)
	}
	q.Add(Queued{SongID: 3, Options: Options{Drums: true}}, true)
	if q.Items[0].SongID != 3 || !q.Items[0].Options.Drums || len(q.Items) != 3 {
		t.Fatalf("%+v", q.Items)
	}
	q.Remove(1)
	first, ok := q.Next()
	if !ok || first.SongID != 3 || len(q.Items) != 1 || !q.Has(2) {
		t.Fatalf("%+v %+v", first, q.Items)
	}
	path := filepath.Join(t.TempDir(), "queue.json")
	if err := SaveQueue(path, &first, q); err != nil {
		t.Fatal(err)
	}
	back := LoadQueue(path)
	if len(back.Items) != 2 || back.Items[0].SongID != 3 || back.Items[1].SongID != 2 {
		t.Fatalf("%+v", back.Items)
	}
	if missing := LoadQueue(filepath.Join(t.TempDir(), "none.json")); len(missing.Snapshot()) != 0 {
		t.Fatal("a missing queue is empty")
	}
	for id := range int64(maxQueued + 20) {
		q.Add(Queued{SongID: id + 10}, false)
	}
	if len(q.Items) != maxQueued {
		t.Fatalf("%d", len(q.Items))
	}
}

func TestFinishedStretchesAreJoinedUp(t *testing.T) {
	var r Ranges
	for _, span := range [][2]int64{{500, 600}, {0, 100}, {90, 200}, {600, 700}, {50, 40}, {300, 400}} {
		r = r.Add(span[0], span[1])
	}
	want := Ranges{{0, 200}, {300, 400}, {500, 700}}
	if !slices.Equal(r, want) {
		t.Fatalf("%v", r)
	}
}
