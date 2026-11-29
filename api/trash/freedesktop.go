package trash

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxSameName = 1000

func numbered(base string, attempt int) string {
	if attempt == 0 {
		return base
	}
	ext := filepath.Ext(base)
	return fmt.Sprintf("%s %d%s", strings.TrimSuffix(base, ext), attempt+1, ext)
}

func free(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, fs.ErrNotExist)
}

func intoFolder(path, folder string) error {
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	for attempt := range maxSameName {
		target := filepath.Join(folder, numbered(filepath.Base(path), attempt))
		if free(target) {
			return os.Rename(path, target)
		}
	}
	return errors.New("the bin already holds too many files with that name")
}

func intoDesktopTrash(path, dataHome string, now time.Time) error {
	files := filepath.Join(dataHome, "Trash", "files")
	notes := filepath.Join(dataHome, "Trash", "info")
	for _, folder := range []string{files, notes} {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			return err
		}
	}
	for attempt := range maxSameName {
		name := numbered(filepath.Base(path), attempt)
		target := filepath.Join(files, name)
		if !free(target) {
			continue
		}
		note := filepath.Join(notes, name+".trashinfo")
		handle, err := os.OpenFile(note, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		_, werr := fmt.Fprintf(handle, "[Trash Info]\nPath=%s\nDeletionDate=%s\n",
			(&url.URL{Path: filepath.ToSlash(path)}).EscapedPath(), now.Format("2006-01-02T15:04:05"))
		if cerr := handle.Close(); werr == nil {
			werr = cerr
		}
		if werr == nil {
			werr = os.Rename(path, target)
		}
		if werr != nil {
			_ = os.Remove(note)
		}
		return werr
	}
	return errors.New("the bin already holds too many files with that name")
}
