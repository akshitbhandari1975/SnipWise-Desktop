//go:build !windows

package updates

import "github.com/snipwise/agent/internal/platform"

type Installer struct{}

func (Installer) Launch(string) error { return platform.ErrUnsupported }

var _ platform.UpdateInstaller = Installer{}
