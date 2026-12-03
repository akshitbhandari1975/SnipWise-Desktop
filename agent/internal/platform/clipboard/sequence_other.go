//go:build !windows

package clipboard

func clipboardSequence() (uint32, bool) { return 0, false }
