package logfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type broken struct{}

func (broken) Write([]byte) (int, error) { return 0, errors.New("no console") }

func openAt(t *testing.T, limit int64, keep int) *Writer {
	t.Helper()
	w, err := Open(filepath.Join(t.TempDir(), "logs"), limit, keep)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w
}

func TestColourCodesNeverReachTheFile(t *testing.T) {
	w := openAt(t, DefaultBytes, 2)
	line := "2026-01-01T00:00:00.000Z \x1b[31mERROR\x1b[0m boom\n"
	if n, err := w.Write([]byte(line)); err != nil || n != len(line) {
		t.Fatalf("%d %v", n, err)
	}
	data, err := os.ReadFile(w.Path())
	if err != nil || string(data) != "2026-01-01T00:00:00.000Z ERROR boom\n" {
		t.Fatalf("%q %v", data, err)
	}
}

func TestOldFilesAreRotatedAndTheOldestIsDropped(t *testing.T) {
	w := openAt(t, 1024, 3)
	for i := range 200 {
		fmt.Fprintf(w, "line %03d %s\n", i, strings.Repeat("x", 40))
	}
	entries, err := os.ReadDir(w.Dir())
	if err != nil || len(entries) != 3 {
		t.Fatalf("files %v %v", entries, err)
	}
	if total := w.TotalBytes(); total > 3*1024 {
		t.Fatalf("the logs grew to %d bytes", total)
	}
	recent := w.Recent(30)
	if len(recent) != 30 || !strings.HasPrefix(recent[29], "line 199 ") || !strings.HasPrefix(recent[0], "line 170 ") {
		t.Fatalf("recent %d %q %q", len(recent), recent[0], recent[len(recent)-1])
	}
}

func TestRecentOfAnEmptyLogIsEmpty(t *testing.T) {
	w := openAt(t, DefaultBytes, 2)
	if got := w.Recent(10); got == nil || len(got) != 0 {
		t.Fatalf("%#v", got)
	}
}

func TestReopeningAddsToTheSameFile(t *testing.T) {
	dir := t.TempDir()
	for _, text := range []string{"first\n", "second\n"} {
		w, err := Open(dir, DefaultBytes, 2)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprint(w, text)
		_ = w.Close()
	}
	data, _ := os.ReadFile(filepath.Join(dir, "practicemusic.log"))
	if string(data) != "first\nsecond\n" {
		t.Fatalf("%q", data)
	}
}

func TestABrokenConsoleDoesNotStopTheFile(t *testing.T) {
	w := openAt(t, DefaultBytes, 2)
	both := Tee(broken{}, w)
	if _, err := both.Write([]byte("kept\n")); err != nil {
		t.Fatal(err)
	}
	if got := w.Recent(1); len(got) != 1 || got[0] != "kept" {
		t.Fatalf("%v", got)
	}
}

func TestACrashFromTheLastRunIsTakenOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "crash.log")
	if TakeCrash(path, 100) != "" {
		t.Fatal("there is no crash yet")
	}
	if err := os.WriteFile(path, []byte("panic: "+strings.Repeat("y", 500)), 0o600); err != nil {
		t.Fatal(err)
	}
	first := TakeCrash(path, 100)
	if !strings.HasPrefix(first, "panic: ") || len(first) != 100 {
		t.Fatalf("%q", first)
	}
	if TakeCrash(path, 100) != "" {
		t.Fatal("the crash was reported twice")
	}
}
