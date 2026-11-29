package trash

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOnlyWholeFilePathsAreAccepted(t *testing.T) {
	if Move("song.mp3") == nil {
		t.Fatal("a relative path was accepted")
	}
	if Move(t.TempDir()) == nil {
		t.Fatal("a folder was accepted")
	}
	if err := Move(filepath.Join(t.TempDir(), "gone.mp3")); err != nil {
		t.Fatalf("a file that is already gone is not a problem: %v", err)
	}
}

func TestTheDesktopTrashKeepsTheFileAndWhereItCameFrom(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "share")
	now := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	for _, text := range []string{"first", "second"} {
		path := write(t, filepath.Join(root, "my music", "a song.mp3"), text)
		if err := intoDesktopTrash(path, data, now); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("the file is still there")
		}
	}
	for name, text := range map[string]string{"a song.mp3": "first", "a song 2.mp3": "second"} {
		kept, err := os.ReadFile(filepath.Join(data, "Trash", "files", name))
		if err != nil || string(kept) != text {
			t.Fatalf("%s: %q %v", name, kept, err)
		}
		note, err := os.ReadFile(filepath.Join(data, "Trash", "info", name+".trashinfo"))
		if err != nil || !strings.Contains(string(note), "my%20music/a%20song.mp3\nDeletionDate=2026-03-04T05:06:07\n") {
			t.Fatalf("%q %v", note, err)
		}
	}
}

func TestAFolderBinNeverOverwrites(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, ".Trash")
	for _, text := range []string{"one", "two", "three"} {
		if err := intoFolder(write(t, filepath.Join(root, "beat.wav"), text), bin); err != nil {
			t.Fatal(err)
		}
	}
	for name, text := range map[string]string{"beat.wav": "one", "beat 2.wav": "two", "beat 3.wav": "three"} {
		kept, err := os.ReadFile(filepath.Join(bin, name))
		if err != nil || string(kept) != text {
			t.Fatalf("%s: %q %v", name, kept, err)
		}
	}
}
