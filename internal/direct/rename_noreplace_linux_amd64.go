//go:build linux && amd64

package direct

import (
	"syscall"
	"unsafe"
)

const (
	sysRenameat2        = 316
	renameNoReplaceFlag = 1
)

func renameFileNoReplace(source, target string) error {
	sourcePointer, err := syscall.BytePtrFromString(source)
	if err != nil {
		return err
	}
	targetPointer, err := syscall.BytePtrFromString(target)
	if err != nil {
		return err
	}
	atCurrentDirectory := -100
	_, _, errno := syscall.Syscall6(
		sysRenameat2,
		uintptr(atCurrentDirectory),
		uintptr(unsafe.Pointer(sourcePointer)),
		uintptr(atCurrentDirectory),
		uintptr(unsafe.Pointer(targetPointer)),
		renameNoReplaceFlag,
		0,
	)
	if errno != 0 {
		return errno
	}
	return nil
}
