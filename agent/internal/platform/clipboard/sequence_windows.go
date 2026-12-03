//go:build windows

package clipboard

import "syscall"

var sequenceNumber = syscall.NewLazyDLL("user32.dll").NewProc("GetClipboardSequenceNumber")

func clipboardSequence() (uint32, bool) {
	value, _, _ := sequenceNumber.Call()
	return uint32(value), value != 0
}
