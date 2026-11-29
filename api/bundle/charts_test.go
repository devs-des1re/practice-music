package bundle

import (
	"os"
	"path/filepath"
	"testing"

	"practice-music/api/trainer"
)

func TestTrainerChartsTravelInTheBackup(t *testing.T) {
	chart := trainer.Chart{
		ID: "0123456789abcdef", Name: "Groove", Source: trainer.SourceGrid, Bpm: 90,
		Bars: trainer.EvenBars(1, 4, 4), Notes: []trainer.Note{{Beat: 1, Lane: trainer.LaneSnare}},
	}
	b := Bundle{Format: Format, Version: Version, Charts: []trainer.Chart{chart, {Name: "no bars"}}}
	path := filepath.Join(t.TempDir(), "backup.zip")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Pack(file, b); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	got, notes, err := Open(path, t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Charts) != 1 || got.Charts[0].ID != chart.ID || len(got.Charts[0].Notes) != 1 || len(notes) != 1 {
		t.Fatalf("%+v %v", got.Charts, notes)
	}
}
