//go:build windows

package updates

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"github.com/snipwise/agent/internal/platform"
)

type Installer struct{}

// Launch starts the per-user Inno installer after the agent has closed its
// database and windows. The installer starts the new app when it finishes.
func (Installer) Launch(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("update: staged installer unavailable: %w", err)
	}
	if info.IsDir() {
		return fmt.Errorf("update: staged installer is a directory")
	}
	command := exec.Command(path, "/SP-", "/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/NOCLOSEAPPLICATIONS")
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := command.Start(); err != nil {
		return fmt.Errorf("update: launch installer: %w", err)
	}
	return command.Process.Release()
}

var _ platform.UpdateInstaller = Installer{}
