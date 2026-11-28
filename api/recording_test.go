package api

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"practice-music/api/library"
)

func takeRig(t *testing.T) (*library.DB, string) {
	t.Helper()
	db, err := library.Open(filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db, t.TempDir()
}

func takeFile(t *testing.T, dir string, size int) string {
	t.Helper()
	path := filepath.Join(dir, takeName(time.Date(2026, 3, 4, 17, 5, 9, 0, time.UTC)))
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestARecordingIsNamedAfterWhenItWasMade(t *testing.T) {
	got := takeName(time.Date(2026, 3, 4, 17, 5, 9, 0, time.UTC))
	if got != "Recording 2026-03-04 17.05.09.wav" {
		t.Fatal(got)
	}
}

func TestASavedRecordingJoinsTheLibraryWithItsTag(t *testing.T) {
	db, dir := takeRig(t)
	path := takeFile(t, dir, 2000)
	title, problem := keepTake(db, path, func(p string) (int64, error) {
		return db.Upsert(library.Song{Path: p, Title: library.TitleFromPath(p), Kind: "audio"})
	})
	if title == "" || problem != "" {
		t.Fatalf("%q %q", title, problem)
	}
	songs, err := db.List(library.Query{Sort: "title"})
	if err != nil || len(songs) != 1 || songs[0].Path != path || !slices.Contains(songs[0].Tags, "recording") {
		t.Fatalf("%+v %v", songs, err)
	}
}

func TestAnEmptyRecordingIsThrownAway(t *testing.T) {
	db, dir := takeRig(t)
	path := takeFile(t, dir, 44)
	title, problem := keepTake(db, path, func(string) (int64, error) {
		t.Fatal("an empty file must not be indexed")
		return 0, nil
	})
	if title != "" || problem != "nothing was recorded" {
		t.Fatalf("%q %q", title, problem)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("the empty file should be gone")
	}
}

func TestAFileThatCannotBeIndexedIsKeptAndNamed(t *testing.T) {
	db, dir := takeRig(t)
	path := takeFile(t, dir, 2000)
	title, problem := keepTake(db, path, func(string) (int64, error) { return 0, errors.New("locked") })
	if title != "" || problem != "the recording is saved as "+filepath.Base(path)+" but could not be added to the library" {
		t.Fatalf("%q %q", title, problem)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("the recording must survive")
	}
	if _, missing := keepTake(db, filepath.Join(dir, "gone.wav"), nil); missing != "the recording file is missing" {
		t.Fatal(missing)
	}
}
