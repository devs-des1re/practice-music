//go:build !windows

package packages

import (
	"context"
	"errors"
	"os/exec"
)

func hideWindow(*exec.Cmd) {}

func WebViewVersion() string { return "" }

func unpackInstaller(context.Context, string, string) error {
	return errors.New("this installer can only be unpacked on Windows")
}
