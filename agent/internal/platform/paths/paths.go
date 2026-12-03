// Package paths owns the OS-specific app-data path and directory permissions.
package paths

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/snipwise/agent/internal/platform"
)

type Local struct{}

// DataDirName is stamped by test bundles so they never open the installed
// application's database. Production builds retain the stable SnipWise path.
var DataDirName = "SnipWise"

func (Local) DatabasePath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config directory: %w", err)
	}
	dir := filepath.Join(base, DataDirName)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("create private data directory: %w", err)
	}
	return filepath.Join(dir, "snipwise.db"), nil
}

// DiagnosticsLog opens (creating if needed) an append-only diagnostic log in
// the private data directory, truncating oversized files so the log cannot
// grow without bound. GUI-subsystem builds have no stderr, so package-level
// slog records would be lost; routing them here keeps failures reportable.
// It must never carry clip content, only stage names and error shapes.
// UpdateDirectory holds downloaded installers apart from the installed app
// and its database, inside the current login profile.
func (Local) UpdateDirectory() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config directory: %w", err)
	}
	return filepath.Join(base, DataDirName, "updates"), nil
}

func (Local) DiagnosticsLog() (*os.File, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("resolve user config directory: %w", err)
	}
	dir := filepath.Join(base, DataDirName)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("create private data directory: %w", err)
	}
	logPath := filepath.Join(dir, "diagnostics.log")
	if info, statErr := os.Stat(logPath); statErr == nil && info.Size() > 1<<20 {
		if truncateErr := os.Truncate(logPath, 0); truncateErr != nil {
			return nil, fmt.Errorf("truncate diagnostics log: %w", truncateErr)
		}
	}
	handle, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return nil, fmt.Errorf("open diagnostics log: %w", err)
	}
	return handle, nil
}

var _ platform.DataPaths = Local{}
