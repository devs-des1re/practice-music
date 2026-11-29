package trash

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

func Move(path string) error {
	if !filepath.IsAbs(path) {
		return errors.New("only a full file path can be moved to the bin")
	}
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.IsDir() {
		return errors.New("that is a folder, not a file")
	}
	if err := moveFile(filepath.Clean(path)); err != nil {
		return err
	}
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("%s was left where it is", filepath.Base(path))
	}
	return nil
}
