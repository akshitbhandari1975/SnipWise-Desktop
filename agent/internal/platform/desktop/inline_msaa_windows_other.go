//go:build windows && !amd64

package desktop

// The direct MSAA COM fallback uses the Windows x64 aggregate calling
// convention. Other architectures keep the UIA and LegacyIAccessible checks.
func inlineMSAAFocusedTextIsSafe(uintptr) bool                  { return false }
func inlineMSAAFocusedRoleState(uintptr) (uint32, uint32, bool) { return 0, 0, false }
