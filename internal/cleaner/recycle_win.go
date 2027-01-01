//go:build windows

package cleaner

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	foDelete          = 0x0003
	fofSilent         = 0x0004
	fofNoConfirmation = 0x0010
	fofAllowUndo      = 0x0040
	fofNoErrorUI      = 0x0400
)

var (
	shell32             = windows.NewLazySystemDLL("shell32.dll")
	procSHFileOperation = shell32.NewProc("SHFileOperationW")
)

type shFileOpStructW struct {
	hwnd                  uintptr
	wFunc                 uint32
	pFrom                 *uint16
	pTo                   *uint16
	fFlags                uint16
	fAnyOperationsAborted int32
	hNameMappings         uintptr
	lpszProgressTitle     *uint16
}

// MoveToRecycleBin moves a file or directory to the Windows Recycle Bin.
func MoveToRecycleBin(path string) error {
	return moveToRecycleBin(path)
}

// moveToRecycleBin moves a file or directory to the Windows Recycle Bin using SHFileOperationW.
func moveToRecycleBin(path string) error {
	utf16Path, err := syscall.UTF16FromString(path)
	if err != nil {
		return err
	}
	// SHFileOperationW requires a double-null-terminated string list.
	utf16Path = append(utf16Path, 0)

	op := shFileOpStructW{
		wFunc:  foDelete,
		pFrom:  &utf16Path[0],
		fFlags: fofAllowUndo | fofNoConfirmation | fofNoErrorUI | fofSilent,
	}
	r1, _, _ := procSHFileOperation.Call(uintptr(unsafe.Pointer(&op)))
	if r1 != 0 {
		return fmt.Errorf("SHFileOperationW failed with code 0x%x", r1)
	}
	if op.fAnyOperationsAborted != 0 {
		return fmt.Errorf("recycle bin operation aborted by Windows")
	}
	return nil
}
