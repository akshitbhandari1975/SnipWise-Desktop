//go:build windows

package desktop

import (
	"errors"
	"testing"
	"unsafe"
)

// SendInput rejects every event when cbSize is not sizeof(INPUT) (40 on x64).
func TestKeyboardInputMatchesINPUTSize(t *testing.T) {
	if size := unsafe.Sizeof(keyboardInput{}); size != 40 {
		t.Fatalf("keyboardInput is %d bytes, INPUT is 40", size)
	}
}

func TestPasteWithoutTargetFails(t *testing.T) {
	h := New(nil)
	if err := h.PasteIntoPrevious(); !errors.Is(err, ErrNoPasteTarget) {
		t.Fatalf("err = %v, want ErrNoPasteTarget", err)
	}
}
