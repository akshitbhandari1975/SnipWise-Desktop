//go:build !windows

package browser

import "errors"

type Opener interface{ Open(string) error }
type System struct{}

func (System) Open(string) error { return errors.New("system browser unavailable on this platform") }
