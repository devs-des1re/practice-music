package logfile

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

const (
	DefaultBytes = 1 << 20
	DefaultKeep  = 4
	baseName     = "practicemusic"
	maxLineRunes = 2000
)

var colourCodes = regexp.MustCompile("\x1b\\[[0-9;]*m")

type Writer struct {
	mu    sync.Mutex
	dir   string
	limit int64
	keep  int
	file  *os.File
	size  int64
}

func Open(dir string, limit int64, keep int) (*Writer, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create the log folder: %w", err)
	}
	w := &Writer{dir: dir, limit: max(limit, 1024), keep: max(keep, 1)}
	if err := w.open(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *Writer) name(index int) string {
	if index == 0 {
		return filepath.Join(w.dir, baseName+".log")
	}
	return filepath.Join(w.dir, fmt.Sprintf("%s.%d.log", baseName, index))
}

func (w *Writer) Dir() string { return w.dir }

func (w *Writer) Path() string { return w.name(0) }

func (w *Writer) open() error {
	file, err := os.OpenFile(w.name(0), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open the log file: %w", err)
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return fmt.Errorf("read the log file: %w", err)
	}
	w.file, w.size = file, info.Size()
	return nil
}

func (w *Writer) rotate() {
	if w.file != nil {
		w.file.Close()
		w.file = nil
	}
	if w.keep == 1 {
		_ = os.Remove(w.name(0))
	} else {
		_ = os.Remove(w.name(w.keep - 1))
		for index := w.keep - 2; index >= 0; index-- {
			_ = os.Rename(w.name(index), w.name(index+1))
		}
	}
	_ = w.open()
}

func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	clean := colourCodes.ReplaceAll(p, nil)
	if w.size > 0 && w.size+int64(len(clean)) > w.limit {
		w.rotate()
	}
	if w.file == nil {
		if err := w.open(); err != nil {
			return len(p), nil
		}
	}
	written, _ := w.file.Write(clean)
	w.size += int64(written)
	return len(p), nil
}

func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}

func (w *Writer) TotalBytes() int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	total := int64(0)
	for index := range w.keep {
		if info, err := os.Stat(w.name(index)); err == nil {
			total += info.Size()
		}
	}
	return total
}

func lastLines(data []byte, count int) []string {
	data = bytes.TrimRight(data, "\r\n")
	if len(data) == 0 || count <= 0 {
		return []string{}
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) > count {
		lines = lines[len(lines)-count:]
	}
	for i, line := range lines {
		line = strings.ToValidUTF8(strings.TrimRight(line, "\r"), "?")
		if runes := []rune(line); len(runes) > maxLineRunes {
			line = string(runes[:maxLineRunes])
		}
		lines[i] = line
	}
	return lines
}

func (w *Writer) Recent(count int) []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := []string{}
	for index := 0; index < w.keep && len(out) < count; index++ {
		data, err := os.ReadFile(w.name(index))
		if err != nil {
			continue
		}
		out = append(lastLines(data, count-len(out)), out...)
	}
	return out
}

type tee []io.Writer

func Tee(writers ...io.Writer) io.Writer { return tee(writers) }

func (t tee) Write(p []byte) (int, error) {
	for _, writer := range t {
		_, _ = writer.Write(p)
	}
	return len(p), nil
}

func TakeCrash(path string, keepBytes int) string {
	data, err := os.ReadFile(path)
	if err != nil || len(bytes.TrimSpace(data)) == 0 {
		return ""
	}
	if len(data) > keepBytes {
		data = data[:keepBytes]
	}
	_ = os.Truncate(path, 0)
	return strings.ToValidUTF8(strings.TrimSpace(string(data)), "?")
}
