package songpack

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"practice-music/api/library"
	"practice-music/api/stems"
)

func quiet(int64, int64, string) {}

func put(t *testing.T, path string, data []byte) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func part(frames int, value byte) []byte {
	data := bytes.Repeat([]byte{value}, 44+frames*4)
	copy(data, "RIFF")
	return data
}

func twoSongs(t *testing.T) []Source {
	t.Helper()
	root := t.TempDir()
	parts := filepath.Join(root, "parts")
	for i, name := range stems.Names {
		put(t, stems.PartPath(parts, name), part(20, byte(i+1)))
	}
	grid := library.Grid{Bpm: 100, BeatsPerBar: 4, Found: true}
	return []Source{
		{
			Path:       put(t, filepath.Join(root, "music", "Tom Sawyer.mp3"), []byte("first song audio")),
			PartFolder: parts,
			Song: Song{
				Title: "Tom Sawyer", Artist: "Rush", Tags: []string{"hard"}, DurationMs: 1000, Kind: "audio", Grid: &grid,
				Sections:    []Section{{Name: "Fill", StartMs: 10, EndMs: 500}},
				Instruments: &Instruments{Model: "fast:six", Frames: 20, Parts: stems.Names, Mix: map[string]stems.Channel{"drums": {Mute: true}}},
			},
		},
		{
			Path: put(t, filepath.Join(root, "other", "Tom Sawyer.mp3"), []byte("second song audio, longer")),
			Song: Song{Title: "Tom Sawyer live", Kind: "audio"},
		},
	}
}

func packed(t *testing.T, sources []Source) string {
	t.Helper()
	var out bytes.Buffer
	if err := Write(context.Background(), &out, "test", sources, quiet); err != nil {
		t.Fatal(err)
	}
	return put(t, filepath.Join(t.TempDir(), "lesson.pmsong"), out.Bytes())
}

func TestAPackCarriesSongsPartsAndPracticeNotes(t *testing.T) {
	pack, err := Open(packed(t, twoSongs(t)))
	if err != nil {
		t.Fatal(err)
	}
	defer pack.Close()
	if len(pack.Manifest.Songs) != 2 || pack.Manifest.Songs[0].Sections[0].Name != "Fill" || pack.Manifest.Songs[0].Grid.Bpm != 100 {
		t.Fatalf("%+v", pack.Manifest)
	}
	if !pack.Manifest.Songs[0].Instruments.Mix["drums"].Mute {
		t.Fatal("the instrument mix was lost")
	}
	library := t.TempDir()
	done := int64(0)
	first, copied, err := pack.PlaceSong(context.Background(), 0, library, &done, quiet)
	if err != nil || !copied || filepath.Base(first) != "Tom Sawyer.mp3" {
		t.Fatalf("%s %v %v", first, copied, err)
	}
	second, copied, err := pack.PlaceSong(context.Background(), 1, library, &done, quiet)
	if err != nil || !copied || filepath.Base(second) != "Tom Sawyer (2).mp3" {
		t.Fatalf("%s %v %v", second, copied, err)
	}
	again, copied, err := pack.PlaceSong(context.Background(), 0, library, &done, quiet)
	if err != nil || copied || again != first {
		t.Fatalf("importing twice must reuse the file: %s %v %v", again, copied, err)
	}
	if data, _ := os.ReadFile(second); string(data) != "second song audio, longer" {
		t.Fatalf("%q", data)
	}
	folder := filepath.Join(t.TempDir(), "cache.part")
	if err := pack.PlaceParts(context.Background(), 0, folder, &done, quiet); err != nil {
		t.Fatal(err)
	}
	for i, name := range stems.Names {
		data, err := os.ReadFile(stems.PartPath(folder, name))
		if err != nil || !bytes.Equal(data, part(20, byte(i+1))) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if done <= 0 || pack.TotalBytes() < done/2 {
		t.Fatalf("%d of %d", done, pack.TotalBytes())
	}
}

func rewrite(t *testing.T, file string, change func(name string, data []byte) (string, []byte, bool)) string {
	t.Helper()
	source, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	for _, entry := range source.File {
		reader, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		var data bytes.Buffer
		_, _ = data.ReadFrom(reader)
		reader.Close()
		name, body, keep := change(entry.Name, data.Bytes())
		if !keep {
			continue
		}
		writer, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = writer.Write(body)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return put(t, filepath.Join(t.TempDir(), "changed.pmsong"), out.Bytes())
}

func TestDamagedOrDishonestPacksAreRefused(t *testing.T) {
	good := packed(t, twoSongs(t))
	cases := map[string]func(string, []byte) (string, []byte, bool){
		"missing part": func(name string, data []byte) (string, []byte, bool) {
			return name, data, !strings.HasSuffix(name, "bass.wav")
		},
		"short part": func(name string, data []byte) (string, []byte, bool) {
			if strings.HasSuffix(name, "bass.wav") {
				return name, data[:10], true
			}
			return name, data, true
		},
		"climbing name": func(name string, data []byte) (string, []byte, bool) {
			if name == "pack.json" {
				return name, bytes.Replace(data, []byte(`"name": "Tom Sawyer.mp3"`), []byte(`"name": "../../evil.mp3"`), 1), true
			}
			return name, data, true
		},
		"program": func(name string, data []byte) (string, []byte, bool) {
			if name == "pack.json" {
				return name, bytes.Replace(data, []byte(`"name": "Tom Sawyer.mp3"`), []byte(`"name": "run.exe"`), 1), true
			}
			return strings.Replace(name, "songs/0/Tom Sawyer.mp3", "songs/0/run.exe", 1), data, true
		},
		"newer": func(name string, data []byte) (string, []byte, bool) {
			if name == "pack.json" {
				return name, bytes.Replace(data, []byte(`"version": 1`), []byte(`"version": 9`), 1), true
			}
			return name, data, true
		},
		"no manifest": func(name string, data []byte) (string, []byte, bool) { return name, data, name != "pack.json" },
	}
	for label, change := range cases {
		if pack, err := Open(rewrite(t, good, change)); err == nil {
			pack.Close()
			t.Errorf("%s was accepted", label)
		}
	}
	if _, err := Open(put(t, filepath.Join(t.TempDir(), "x.pmsong"), []byte("not a zip"))); err == nil {
		t.Error("rubbish was accepted")
	}
}

func TestASwappedSongIsNotAdded(t *testing.T) {
	swapped := rewrite(t, packed(t, twoSongs(t)), func(name string, data []byte) (string, []byte, bool) {
		if name == "songs/0/Tom Sawyer.mp3" {
			return name, bytes.ToUpper(data), true
		}
		return name, data, true
	})
	pack, err := Open(swapped)
	if err != nil {
		t.Fatal(err)
	}
	defer pack.Close()
	folder := t.TempDir()
	done := int64(0)
	if _, _, err := pack.PlaceSong(context.Background(), 0, folder, &done, quiet); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("%v", err)
	}
	if left, _ := os.ReadDir(folder); len(left) != 0 {
		t.Fatalf("%d files left behind", len(left))
	}
}

func TestFileNamesAreMadeSafe(t *testing.T) {
	for in, want := range map[string]string{
		`..\..\Windows\evil<>:|?.MP3`: "evil.mp3",
		"/etc/passwd":                 "passwd",
		"CON.mp3":                     "song.mp3",
		"lpt1.wav":                    "song.wav",
		"  .. .flac":                  "song.flac",
		"Rock & Roll (Live) [2].m4a":  "Rock & Roll (Live) [2].m4a",
	} {
		if got := SafeName(in); got != want {
			t.Errorf("%q became %q, want %q", in, got, want)
		}
	}
}

func TestACancelledExportStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out bytes.Buffer
	if err := Write(ctx, &out, "test", twoSongs(t), quiet); err == nil {
		t.Fatal("it kept going")
	}
	if err := Write(context.Background(), &out, "test", nil, quiet); err == nil {
		t.Fatal("an empty pack was made")
	}
}
