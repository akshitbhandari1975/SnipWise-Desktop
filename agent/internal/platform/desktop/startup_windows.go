//go:build windows

package desktop

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows/registry"
)

const startupRegistryPath = `Software\Microsoft\Windows\CurrentVersion\Run`

// ConfigureStartup registers this portable executable for the current user's
// interactive login session. It never installs a Windows Service.
func ConfigureStartup(enabled bool) error {
	if !enabled {
		key, err := registry.OpenKey(registry.CURRENT_USER, startupRegistryPath, registry.SET_VALUE)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("startup: open Run key: %w", err)
		}
		defer func() { _ = key.Close() }()
		if err := key.DeleteValue("SnipWise"); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("startup: remove entry: %w", err)
		}
		return nil
	}
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("startup: locate executable: %w", err)
	}
	command := `"` + executable + `" --background`
	if len(command) > 260 {
		return fmt.Errorf("startup: executable path exceeds Windows Run key limit")
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, startupRegistryPath, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("startup: create Run entry: %w", err)
	}
	defer func() { _ = key.Close() }()
	if err := key.SetStringValue("SnipWise", command); err != nil {
		return fmt.Errorf("startup: save Run entry: %w", err)
	}
	return nil
}
