//go:build !windows

package packages

import (
	"os/exec"
)

func hideWindow(*exec.Cmd) {}

func WebViewVersion() string { return "" }
