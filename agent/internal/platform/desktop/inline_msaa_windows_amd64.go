//go:build windows && amd64

package desktop

import (
	"runtime"
	"syscall"
	"unsafe"
)

// VARIANT is 16 bytes on Windows amd64. Its 16-byte by-value COM arguments
// are passed indirectly by the Windows x64 calling convention.
type inlineMSAAVariant struct {
	VT       uint16
	Reserved [3]uint16
	Value    uint64
}

var (
	inlineAccessibleObjectFromWindow = syscall.NewLazyDLL("oleacc.dll").NewProc("AccessibleObjectFromWindow")
	inlineVariantClear               = syscall.NewLazyDLL("oleaut32.dll").NewProc("VariantClear")
	iidInlineIAccessible             = syscall.GUID{Data1: 0x618736e0, Data2: 0x3c3d, Data3: 0x11cf, Data4: [8]byte{0x81, 0x0c, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}
)

func inlineMSAAClear(value *inlineMSAAVariant) {
	inlineVariantClear.Call(uintptr(unsafe.Pointer(value)))
}

func inlineMSAAObjectRoleState(object uintptr, childID uint32) (uint32, uint32, bool) {
	// The x64 ABI passes a 16-byte by-value VARIANT through a caller-owned,
	// 16-byte-aligned temporary. Go's natural alignment for this struct is 8.
	storage := new([4]uint64)
	var pinned runtime.Pinner
	pinned.Pin(storage)
	defer pinned.Unpin()
	childPtr := (uintptr(unsafe.Pointer(&storage[0])) + 15) &^ uintptr(15)
	*(*inlineMSAAVariant)(unsafe.Pointer(childPtr)) = inlineMSAAVariant{VT: 3, Value: uint64(childID)} // VT_I4.
	var role, state inlineMSAAVariant
	hr := inlineCOMCall(comMethod(object, 13), object, childPtr, uintptr(unsafe.Pointer(&role))) // get_accRole
	if int32(hr) < 0 {
		inlineMSAAClear(&role)
		return 0, 0, false
	}
	defer inlineMSAAClear(&role)
	hr = inlineCOMCall(comMethod(object, 14), object, childPtr, uintptr(unsafe.Pointer(&state))) // get_accState
	runtime.KeepAlive(storage)
	if int32(hr) < 0 {
		inlineMSAAClear(&state)
		return 0, 0, false
	}
	defer inlineMSAAClear(&state)
	if role.VT != 3 || state.VT != 3 {
		return 0, 0, false
	}
	return uint32(role.Value), uint32(state.Value), true
}

func inlineMSAAFocusedRoleState(focusWindow uintptr) (uint32, uint32, bool) {
	if focusWindow == 0 {
		return 0, 0, false
	}
	var root uintptr
	hr, _, _ := inlineAccessibleObjectFromWindow.Call(focusWindow, 0xfffffffc, uintptr(unsafe.Pointer(&iidInlineIAccessible)), uintptr(unsafe.Pointer(&root))) // OBJID_CLIENT
	if int32(hr) < 0 || root == 0 {
		return 0, 0, false
	}
	defer inlineCOMRelease(root)
	var focus inlineMSAAVariant
	hr = inlineCOMCall(comMethod(root, 18), root, uintptr(unsafe.Pointer(&focus))) // get_accFocus
	if int32(hr) < 0 {
		inlineMSAAClear(&focus)
		return 0, 0, false
	}
	defer inlineMSAAClear(&focus)
	object := root
	var childID uint32
	switch focus.VT {
	case 3: // VT_I4: a simple child of the window's client object.
		childID = uint32(focus.Value)
	case 9: // VT_DISPATCH: a full focused accessibility object.
		dispatch := uintptr(focus.Value)
		if dispatch == 0 {
			return 0, 0, false
		}
		var focused uintptr
		hr = inlineCOMCall(comMethod(dispatch, 0), dispatch, uintptr(unsafe.Pointer(&iidInlineIAccessible)), uintptr(unsafe.Pointer(&focused))) // QueryInterface
		if int32(hr) < 0 || focused == 0 {
			return 0, 0, false
		}
		defer inlineCOMRelease(focused)
		object = focused
	default:
		return 0, 0, false
	}
	return inlineMSAAObjectRoleState(object, childID)
}

func inlineMSAAFocusedTextIsSafe(focusWindow uintptr) bool {
	role, state, ok := inlineMSAAFocusedRoleState(focusWindow)
	return ok && inlineLegacyTextEligible(role, state)
}
