//go:build windows

package desktop

// EnableDPIAwareness runs before any native window is created. Windows then
// gives WebView2 physical pixels instead of stretching a low-DPI bitmap,
// which otherwise makes every glyph in the dashboard look soft.
func EnableDPIAwareness() {
	proc := user32.NewProc("SetProcessDpiAwarenessContext")
	if err := proc.Find(); err == nil {
		const perMonitorAwareV2 = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
		if ok, _, _ := proc.Call(perMonitorAwareV2); ok != 0 {
			return
		}
	}
	legacy := user32.NewProc("SetProcessDPIAware")
	if err := legacy.Find(); err == nil {
		legacy.Call()
	}
}
