//go:build windows

package browser

import (
	"errors"
	"syscall"
	"unsafe"
)

type Opener interface{ Open(string) error }
type System struct{}

func (System) Open(target string) error {
	value, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	verb, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	result, _, callErr := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW").Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(value)), 0, 0, 1)
	if result <= 32 {
		return errors.Join(errors.New("could not open system browser"), callErr)
	}
	return nil
}
