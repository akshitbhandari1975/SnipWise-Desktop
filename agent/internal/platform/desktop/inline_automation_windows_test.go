//go:build windows

package desktop

import (
	"runtime"
	"testing"
	"unsafe"
)

// Exercises the real SDK ABI without reading another app's field or injecting input.
func TestInlineAutomationTimeouts(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := coInitializeEx.Call(0, 0)
	if int32(hr) < 0 {
		t.Fatalf("COM initialization: %#x", hr)
	}
	defer coUninitialize.Call()
	automation, err := newInlineAutomation()
	if err != nil {
		t.Fatal(err)
	}
	defer inlineCOMRelease(automation)
	for _, slot := range []uintptr{60, 62} {
		var timeout uint32
		hr := inlineCOMCall(comMethod(automation, slot), automation, uintptr(unsafe.Pointer(&timeout)))
		if int32(hr) < 0 || timeout != 200 {
			t.Fatalf("timeout getter %d: hr=%#x value=%d", slot, hr, timeout)
		}
	}
}
