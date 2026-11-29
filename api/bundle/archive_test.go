package bundle

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"practice-music/api/drums"
)

func put(t *testing.T, path string, data []byte) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func withSounds(t *testing.T, files ...string) Bundle {
	t.Helper()
	b := sample(t)
	kit := drums.Default()
	kit.Port = "My module"
	kit.Kit = drums.KitMuldjord
	snare := drums.PadIndex(kit, "snare")
	kit.Pads[snare].Sound, kit.Pads[snare].Files = drums.SoundCustom, files
	kit.Pads[snare].Notes = []int{38, 60}
	kit.Pads[drums.PadIndex(kit, "kick")].GainDb = -3
	b.Drums = &kit
	return b
}

func pack(t *testing.T, b Bundle) (string, int, []string) {
	t.Helper()
	var out bytes.Buffer
	count, notes, err := Pack(&out, b)
	if err != nil {
		t.Fatal(err)
	}
	return put(t, filepath.Join(t.TempDir(), "backup.zip"), out.Bytes()), count, notes
}

func TestDrumSettingsAndOwnSoundsMoveToAnotherComputer(t *testing.T) {
	mine := t.TempDir()
	soft := put(t, filepath.Join(mine, "soft hit.wav"), []byte("soft sound"))
	hard := put(t, filepath.Join(mine, "other", "soft hit.wav"), []byte("hard sound"))
	archive, count, notes := pack(t, withSounds(t, soft, hard))
	if count != 2 || len(notes) != 0 {
		t.Fatalf("%d %v", count, notes)
	}
	if err := os.RemoveAll(mine); err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	got, notes, err := Open(archive, folder, home)
	if err != nil || len(notes) != 0 {
		t.Fatalf("%v %v", notes, err)
	}
	snare := got.Drums.Pads[drums.PadIndex(*got.Drums, "snare")]
	if snare.Sound != drums.SoundCustom || len(snare.Files) != 2 || len(snare.Notes) != 2 {
		t.Fatalf("snare %+v", snare)
	}
	for i, want := range []string{"soft sound", "hard sound"} {
		if !strings.HasPrefix(snare.Files[i], folder) || filepath.Base(snare.Files[i]) != "soft hit.wav" {
			t.Fatalf("file %d went to %s", i, snare.Files[i])
		}
		data, err := os.ReadFile(snare.Files[i])
		if err != nil || string(data) != want {
			t.Fatalf("file %d: %q %v", i, data, err)
		}
	}
	kick := got.Drums.Pads[drums.PadIndex(*got.Drums, "kick")]
	if got.Drums.Port != "My module" || got.Drums.Kit != drums.KitMuldjord || kick.GainDb != -3 {
		t.Fatalf("drums %+v", got.Drums)
	}
}

func TestSoundsStillWhereTheyWereAreNotCopied(t *testing.T) {
	hit := put(t, filepath.Join(t.TempDir(), "hit.flac"), []byte("a hit"))
	archive, _, _ := pack(t, withSounds(t, hit))
	folder := t.TempDir()
	got, _, err := Open(archive, folder, home)
	if err != nil {
		t.Fatal(err)
	}
	if files := got.Drums.Pads[drums.PadIndex(*got.Drums, "snare")].Files; len(files) != 1 || files[0] != hit {
		t.Fatalf("%v", files)
	}
	if entries, _ := os.ReadDir(folder); len(entries) != 0 {
		t.Fatal("something was copied")
	}
}

func TestAMissingSoundIsNamedAndTheRestIsSaved(t *testing.T) {
	_, count, notes := pack(t, withSounds(t, filepath.Join(t.TempDir(), "lost.wav")))
	if count != 0 || len(notes) != 1 || !strings.Contains(notes[0], "lost.wav") {
		t.Fatalf("%d %v", count, notes)
	}
}

func rewrite(t *testing.T, path string, change func(name string, data []byte) (string, []byte)) string {
	t.Helper()
	source, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	for _, file := range source.File {
		reader, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		var data bytes.Buffer
		if _, err := data.ReadFrom(reader); err != nil {
			t.Fatal(err)
		}
		reader.Close()
		name, body := change(file.Name, data.Bytes())
		writer, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return put(t, filepath.Join(t.TempDir(), "changed.zip"), out.Bytes())
}

func TestAChangedSoundIsRefused(t *testing.T) {
	mine := t.TempDir()
	hit := put(t, filepath.Join(mine, "hit.wav"), []byte("real"))
	archive, _, _ := pack(t, withSounds(t, hit))
	_ = os.Remove(hit)
	changed := rewrite(t, archive, func(name string, data []byte) (string, []byte) {
		if strings.HasPrefix(name, "sounds/") {
			return name, []byte("swapped")
		}
		return name, data
	})
	folder := t.TempDir()
	_, notes, err := Open(changed, folder, home)
	if err != nil || len(notes) != 1 || !strings.Contains(notes[0], "does not match") {
		t.Fatalf("%v %v", notes, err)
	}
	found := 0
	_ = filepath.Walk(folder, func(_ string, info os.FileInfo, _ error) error {
		if info != nil && !info.IsDir() {
			found++
		}
		return nil
	})
	if found != 0 {
		t.Fatalf("%d files were left behind", found)
	}
}

func TestNamesInABackupCannotLeaveTheSoundFolder(t *testing.T) {
	if got := safeName(`..\..\Windows\evil<>:"|?*.exe.wav`, ".wav"); got != "evilexe.wav" {
		t.Fatalf("%q", got)
	}
	if got := safeName("/etc/../..", ".wav"); got != "sound.wav" {
		t.Fatalf("%q", got)
	}
	b := withSounds(t)
	b.Sounds = []SoundFile{{Path: "/x/hit.wav", Entry: "sounds/../../escape.wav", SHA256: "../../escape"}}
	data, err := Encode(b)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	writer, _ := archive.Create(settingsEntry)
	_, _ = writer.Write(data)
	_ = archive.Close()
	path := put(t, filepath.Join(t.TempDir(), "bad.zip"), out.Bytes())
	_, notes, err := Open(path, t.TempDir(), home)
	if err != nil || len(notes) != 1 || !strings.Contains(notes[0], "not usable") {
		t.Fatalf("%v %v", notes, err)
	}
}

func TestAnOlderJsonExportStillOpensWithoutTouchingTheDrums(t *testing.T) {
	b := sample(t)
	b.Version = 1
	data := encode(t, b)
	var loose map[string]any
	if err := json.Unmarshal(data, &loose); err != nil {
		t.Fatal(err)
	}
	if _, has := loose["drums"]; has {
		t.Fatal("an export without drums must not carry them")
	}
	got, notes, err := Open(put(t, filepath.Join(t.TempDir(), "old.json"), data), t.TempDir(), home)
	if err != nil || got.Drums != nil || len(notes) != 0 {
		t.Fatalf("%+v %v %v", got.Drums, notes, err)
	}
}

func TestZipsThatAreNotBackupsAreRefused(t *testing.T) {
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	writer, _ := archive.Create("photo.jpg")
	_, _ = writer.Write([]byte("x"))
	_ = archive.Close()
	for _, body := range [][]byte{out.Bytes(), []byte("PK\x03\x04 broken")} {
		if _, _, err := Open(put(t, filepath.Join(t.TempDir(), "x.zip"), body), t.TempDir(), home); err == nil {
			t.Fatal("accepted")
		}
	}
}
