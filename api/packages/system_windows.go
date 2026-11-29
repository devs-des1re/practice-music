package packages

import (
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"
)

const noWindow = 0x08000000

func hideWindow(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: noWindow}
}

var webViewKeys = []string{
	`HKLM\SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`,
	`HKLM\SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`,
	`HKCU\Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`,
}

func WebViewVersion() string {
	for _, key := range webViewKeys {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		command := exec.CommandContext(ctx, "reg.exe", "query", key, "/v", "pv")
		hideWindow(command)
		output, err := command.Output()
		cancel()
		if err != nil {
			continue
		}
		fields := strings.Fields(string(output))
		if at := slices.Index(fields, "REG_SZ"); at >= 0 && at+1 < len(fields) {
			return fields[at+1]
		}
	}
	return ""
}

func unpackInstaller(ctx context.Context, installer, target string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, "msiexec.exe")
	command.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: noWindow,
		CmdLine:       fmt.Sprintf(`msiexec.exe /a "%s" /qn TARGETDIR="%s"`, installer, target),
	}
	if err := command.Run(); err != nil {
		return fmt.Errorf("Windows could not unpack the installer: %w", err)
	}
	return nil
}
