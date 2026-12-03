//go:build windows && amd64

package desktop

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

func TestInlineDescendantScanRequiresOneVerifiedFocusedEditor(t *testing.T) {
	type node struct {
		vtbl uintptr
		id   uintptr
	}
	type properties struct {
		kind      int32
		focused   bool
		focusable bool
		enabled   bool
		password  bool
	}
	values := [3]properties{
		{kind: 50033, enabled: true}, // focused Pane, supplied by the caller
		{kind: 50004, focused: true, focusable: true, enabled: true},
		{kind: 50000, focusable: true, enabled: true},
	}
	var elementMethods [46]uintptr
	var walkerMethods [10]uintptr
	nodes := [3]node{}
	walker := node{}
	walkFail := false
	for i := range nodes {
		nodes[i] = node{vtbl: uintptr(unsafe.Pointer(&elementMethods[0])), id: uintptr(i)}
	}
	walker.vtbl = uintptr(unsafe.Pointer(&walkerMethods[0]))
	release := syscall.NewCallback(func(uintptr) uintptr { return 1 })
	elementMethods[2], walkerMethods[2] = release, release
	boolProperty := func(index uintptr, value func(properties) bool) {
		elementMethods[index] = syscall.NewCallback(func(this, out uintptr) uintptr {
			if value(values[(*node)(unsafe.Pointer(this)).id]) {
				*(*int32)(unsafe.Pointer(out)) = 1
			}
			return 0
		})
	}
	boolProperty(26, func(p properties) bool { return p.focused })
	boolProperty(27, func(p properties) bool { return p.focusable })
	boolProperty(28, func(p properties) bool { return p.enabled })
	boolProperty(35, func(p properties) bool { return p.password })
	elementMethods[21] = syscall.NewCallback(func(this, out uintptr) uintptr {
		*(*int32)(unsafe.Pointer(out)) = values[(*node)(unsafe.Pointer(this)).id].kind
		return 0
	})
	elementMethods[45] = syscall.NewCallback(func(_ uintptr, _ uintptr) uintptr { return 0x80004002 })
	elementMethods[14] = syscall.NewCallback(func(_ uintptr, _ uintptr, _ uintptr, _ uintptr) uintptr { return 0x80004002 })
	walkerMethods[4] = syscall.NewCallback(func(_ uintptr, parent, out uintptr) uintptr {
		if walkFail && (*node)(unsafe.Pointer(parent)).id == 1 {
			return 0x80004005
		}
		if (*node)(unsafe.Pointer(parent)).id == 0 {
			*(*uintptr)(unsafe.Pointer(out)) = uintptr(unsafe.Pointer(&nodes[1]))
		}
		return 0
	})
	walkerMethods[6] = syscall.NewCallback(func(_ uintptr, current, out uintptr) uintptr {
		if (*node)(unsafe.Pointer(current)).id == 1 {
			*(*uintptr)(unsafe.Pointer(out)) = uintptr(unsafe.Pointer(&nodes[2]))
		}
		return 0
	})
	check := func(want bool) {
		t.Helper()
		got, detail := inlineFocusedEditorDescendant(uintptr(unsafe.Pointer(&walker)), uintptr(unsafe.Pointer(&nodes[0])))
		if got != want {
			t.Fatalf("verified=%t want=%t detail=%q", got, want, detail)
		}
	}
	check(true)
	values[2].focused = true // another focused control makes the tree ambiguous
	check(false)
	values[2].focused = false
	values[1].password = true
	check(false)
	values[1].password = false
	values[1].enabled = false
	check(false)
	values[1].enabled = true
	values[1].focusable = false
	check(false)
	values[1].focusable = true
	values[1].kind = 50000
	check(false)
	values[1].kind = 50004
	walkFail = true
	check(false)
	runtime.KeepAlive(nodes)
	runtime.KeepAlive(walker)
	runtime.KeepAlive(elementMethods)
	runtime.KeepAlive(walkerMethods)
}
