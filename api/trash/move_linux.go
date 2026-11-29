package trash

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

func moveFile(path string) error {
	if gio, err := exec.LookPath("gio"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if exec.CommandContext(ctx, gio, "trash", "--", path).Run() == nil {
			return nil
		}
	}
	dataHome := os.Getenv("XDG_DATA_HOME")
	if dataHome == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		dataHome = filepath.Join(home, ".local", "share")
	}
	err := intoDesktopTrash(path, dataHome, time.Now())
	if errors.Is(err, syscall.EXDEV) {
		return errors.New("it is on another drive, so it could not be moved to the Trash and was left where it is")
	}
	return err
}
