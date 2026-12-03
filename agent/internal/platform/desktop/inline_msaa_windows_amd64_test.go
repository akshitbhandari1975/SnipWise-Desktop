//go:build windows && amd64

package desktop

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

func TestInlineMSAAVariantMatchesWindowsX64ABI(t *testing.T) {
	var value inlineMSAAVariant
	if unsafe.Sizeof(value) != 16 || unsafe.Offsetof(value.Value) != 8 {
		t.Fatal("MSAA VARIANT layout does not match the Windows x64 ABI")
	}
}

func TestInlineMSAAByValueChildArgument(t *testing.T) {
	var methods [15]uintptr
	var object [1]uintptr
	var calls int
	role := syscall.NewCallback(func(_ uintptr, child uintptr, out uintptr) uintptr {
		if child%16 != 0 || (*inlineMSAAVariant)(unsafe.Pointer(child)).VT != 3 || (*inlineMSAAVariant)(unsafe.Pointer(child)).Value != 7 {
			return 0x80070057 // E_INVALIDARG
		}
		*(*inlineMSAAVariant)(unsafe.Pointer(out)) = inlineMSAAVariant{VT: 3, Value: 0x2a}
		calls++
		return 0
	})
	state := syscall.NewCallback(func(_ uintptr, child uintptr, out uintptr) uintptr {
		if child%16 != 0 || (*inlineMSAAVariant)(unsafe.Pointer(child)).Value != 7 {
			return 0x80070057
		}
		*(*inlineMSAAVariant)(unsafe.Pointer(out)) = inlineMSAAVariant{VT: 3, Value: 0x4 | 0x100000}
		calls++
		return 0
	})
	methods[13], methods[14] = role, state
	object[0] = uintptr(unsafe.Pointer(&methods[0]))
	gotRole, gotState, ok := inlineMSAAObjectRoleState(uintptr(unsafe.Pointer(&object[0])), 7)
	runtime.KeepAlive(methods)
	runtime.KeepAlive(object)
	if !ok || gotRole != 0x2a || gotState != 0x4|0x100000 || calls != 2 {
		t.Fatalf("MSAA child argument failed: role=%#x state=%#x ok=%t calls=%d", gotRole, gotState, ok, calls)
	}
}

func TestInlineWritableTextPatternRequiresWritableValueAndText(t *testing.T) {
	var elementMethods [15]uintptr
	var valueMethods [6]uintptr
	var textMethods [3]uintptr
	element := [1]uintptr{uintptr(unsafe.Pointer(&elementMethods[0]))}
	value := [1]uintptr{uintptr(unsafe.Pointer(&valueMethods[0]))}
	text := [1]uintptr{uintptr(unsafe.Pointer(&textMethods[0]))}
	readOnly := int32(0)
	hasText := true
	release := syscall.NewCallback(func(uintptr) uintptr { return 1 })
	valueMethods[2], textMethods[2] = release, release
	valueMethods[5] = syscall.NewCallback(func(_ uintptr, out uintptr) uintptr {
		*(*int32)(unsafe.Pointer(out)) = readOnly
		return 0
	})
	elementMethods[14] = syscall.NewCallback(func(_ uintptr, id uintptr, _ uintptr, out uintptr) uintptr {
		switch id {
		case 10002:
			*(*uintptr)(unsafe.Pointer(out)) = uintptr(unsafe.Pointer(&value[0]))
		case 10014:
			if !hasText {
				return 0x80004002 // E_NOINTERFACE
			}
			*(*uintptr)(unsafe.Pointer(out)) = uintptr(unsafe.Pointer(&text[0]))
		default:
			return 0x80004002
		}
		return 0
	})
	if !inlineWritableTextPatternIsSafe(uintptr(unsafe.Pointer(&element[0]))) {
		t.Fatal("writable text pattern rejected")
	}
	readOnly = 1
	if inlineWritableTextPatternIsSafe(uintptr(unsafe.Pointer(&element[0]))) {
		t.Fatal("read-only value pattern accepted")
	}
	readOnly, hasText = 0, false
	if inlineWritableTextPatternIsSafe(uintptr(unsafe.Pointer(&element[0]))) {
		t.Fatal("value pattern without text pattern accepted")
	}
	runtime.KeepAlive(elementMethods)
	runtime.KeepAlive(valueMethods)
	runtime.KeepAlive(textMethods)
	runtime.KeepAlive(value)
	runtime.KeepAlive(text)
}
