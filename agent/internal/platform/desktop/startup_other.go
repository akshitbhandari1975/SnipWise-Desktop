//go:build !windows

package desktop

import "github.com/snipwise/agent/internal/platform"

func ConfigureStartup(bool) error { return platform.ErrUnsupported }
