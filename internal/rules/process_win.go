//go:build windows

package rules

import (
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// RunningProcesses returns a lowercase set of currently running executable base names.
func RunningProcesses() (map[string]bool, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)

	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return nil, err
	}
	procs := make(map[string]bool, 128)
	for {
		name := strings.ToLower(syscall.UTF16ToString(pe.ExeFile[:]))
		if name != "" {
			procs[name] = true
		}
		if err := windows.Process32Next(snap, &pe); err != nil {
			if err == windows.ERROR_NO_MORE_FILES {
				break
			}
			return procs, err
		}
	}
	return procs, nil
}
