//go:build windows

package desktop

// Paste-on-pick is the Win+V habit: open the dock from any app, pick a clip,
// and it lands where the cursor was. It works for images in apps where a
// drag is awkward (Figma, Canva, ChatGPT, Claude, browsers), because every
// one of them accepts Ctrl+V. The clip is put on the clipboard by the normal
// restore path first, so the self-write guard still applies.

import (
	"errors"
	"os"
	"time"
	"unsafe"
)

var (
	sendInputProc      = user32.NewProc("SendInput")
	isWindowProc       = user32.NewProc("IsWindow")
	getWindowProcessID = user32.NewProc("GetWindowThreadProcessId")
)

// ErrNoPasteTarget means there is no app to paste into (the dock was opened
// from SnipWise itself, or that window has closed).
var ErrNoPasteTarget = errors.New("desktop: no app to paste into")

type keyboardInput struct {
	Type  uint32
	_     uint32
	VK    uint16
	Scan  uint16
	Flags uint32
	Time  uint32
	_     uint32
	Extra uintptr
	_     [8]byte // INPUT is the size of its largest member (MOUSEINPUT)
}

func ownWindow(hwnd uintptr) bool {
	var pid uint32
	getWindowProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return pid == uint32(os.Getpid())
}

// rememberPasteTarget records the app the user was in when the dock opened.
func (h *Host) rememberPasteTarget() {
	if foreground, _, _ := getForegroundWindow.Call(); foreground != 0 && !ownWindow(foreground) {
		h.pasteTarget.Store(foreground)
	}
}

// PasteIntoPrevious hides the dock, returns focus to the remembered app and
// sends Ctrl+V. Call it after the clip is on the clipboard.
func (h *Host) PasteIntoPrevious() error {
	target := h.pasteTarget.Load()
	if target == 0 {
		return ErrNoPasteTarget
	}
	if ok, _, _ := isWindowProc.Call(target); ok == 0 {
		h.pasteTarget.Store(0)
		return ErrNoPasteTarget
	}
	h.HideWindow()
	// SetForegroundWindow is allowed: SnipWise is the foreground app right now.
	foregroundWindow.Call(target)
	time.Sleep(90 * time.Millisecond)
	const (
		vkControl = 0x11
		vkV       = 0x56
		keyUp     = 0x0002
	)
	inputs := []keyboardInput{
		{Type: 1, VK: vkControl},
		{Type: 1, VK: vkV},
		{Type: 1, VK: vkV, Flags: keyUp},
		{Type: 1, VK: vkControl, Flags: keyUp},
	}
	sent, _, err := sendInputProc.Call(uintptr(len(inputs)), uintptr(unsafe.Pointer(&inputs[0])), unsafe.Sizeof(inputs[0]))
	if int(sent) != len(inputs) {
		return err
	}
	return nil
}
