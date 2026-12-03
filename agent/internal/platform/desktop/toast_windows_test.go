//go:build windows

package desktop

import (
	"os"
	"testing"
	"time"
)

// Opt-in because the native toast briefly appears and plays the system sound.
func TestCaptureToastAppearsWithoutAnAppWindow(t *testing.T) {
	if os.Getenv("SNIPWISE_WINDOWS_UI_TEST") != "1" {
		t.Skip("set SNIPWISE_WINDOWS_UI_TEST=1 for the native window smoke test")
	}
	toast := newCaptureToast()
	defer toast.close()
	if toast.hwnd.Load() == 0 {
		t.Fatal("native toast window was not created")
	}
	if !playCaptureSound() {
		t.Fatal("bundled capture sound could not be played")
	}
	if err := toast.show(notice{"Text saved", "Kept privately on this device"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		visible, _, _ := isWindowVisibleProc.Call(toast.hwnd.Load())
		if visible != 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("native toast did not become visible")
}
