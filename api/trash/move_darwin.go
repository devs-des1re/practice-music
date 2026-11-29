package trash

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

func moveFile(path string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	err = intoFolder(path, filepath.Join(home, ".Trash"))
	if errors.Is(err, syscall.EXDEV) {
		return errors.New("it is on another drive, so it could not be moved to the Trash and was left where it is")
	}
	return err
}
