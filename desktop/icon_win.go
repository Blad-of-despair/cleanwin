//go:build windows

package main

import (
	_ "embed"
	"encoding/binary"
	"os"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

//go:embed cleanwin.ico
var appIconICO []byte

const (
	wmSetIcon = 0x0080
	iconSmall = 0
	iconBig   = 1
)

var (
	user32Icon                 = windows.NewLazySystemDLL("user32.dll")
	procEnumWindows            = user32Icon.NewProc("EnumWindows")
	procGetWindowThreadPID     = user32Icon.NewProc("GetWindowThreadProcessId")
	procCreateIconFromResEx    = user32Icon.NewProc("CreateIconFromResourceEx")
	procSendMessageW           = user32Icon.NewProc("SendMessageW")
	procIsWindowVisible        = user32Icon.NewProc("IsWindowVisible")
)

func extractICOFrame(ico []byte, wantSize int) []byte {
	if len(ico) < 6 {
		return nil
	}
	count := int(binary.LittleEndian.Uint16(ico[4:6]))
	if count == 0 || len(ico) < 6+count*16 {
		return nil
	}
	bestOff, bestLen, bestDiff := 0, 0, 999999
	for i := 0; i < count; i++ {
		e := ico[6+i*16 : 6+(i+1)*16]
		w := int(e[0])
		if w == 0 {
			w = 256
		}
		size := int(binary.LittleEndian.Uint32(e[8:12]))
		off := int(binary.LittleEndian.Uint32(e[12:16]))
		if off+size > len(ico) || size <= 0 {
			continue
		}
		diff := w - wantSize
		if diff < 0 {
			diff = -diff
		}
		if diff < bestDiff {
			bestDiff = diff
			bestOff = off
			bestLen = size
		}
	}
	if bestLen == 0 {
		return nil
	}
	return ico[bestOff : bestOff+bestLen]
}

func createHICON(ico []byte, wantSize int) uintptr {
	frame := extractICOFrame(ico, wantSize)
	if len(frame) == 0 {
		return 0
	}
	h, _, _ := procCreateIconFromResEx.Call(
		uintptr(unsafe.Pointer(&frame[0])),
		uintptr(len(frame)),
		1,          // fIcon = TRUE
		0x00030000, // dwVer
		uintptr(wantSize),
		uintptr(wantSize),
		0,
	)
	return h
}

func findOwnMainHWND() uintptr {
	myPID := uint32(os.Getpid())
	var found uintptr
	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		var pid uint32
		_, _, _ = procGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid != myPID {
			return 1
		}
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis != 0 {
			found = hwnd
			return 0
		}
		return 1
	})
	_, _, _ = procEnumWindows.Call(cb, 0)
	return found
}

// applyWindowIcon sets the embedded CleanWin icon on the native Windows taskbar and Alt+Tab window.
func applyWindowIcon() {
	if len(appIconICO) == 0 {
		return
	}
	smallIcon := createHICON(appIconICO, 32)
	bigIcon := createHICON(appIconICO, 256)
	if smallIcon == 0 && bigIcon == 0 {
		return
	}
	// Poll briefly (up to 3s) for Wails' top-level HWND to become visible.
	for i := 0; i < 30; i++ {
		hwnd := findOwnMainHWND()
		if hwnd != 0 {
			if smallIcon != 0 {
				_, _, _ = procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, smallIcon)
			}
			if bigIcon != 0 {
				_, _, _ = procSendMessageW.Call(hwnd, wmSetIcon, iconBig, bigIcon)
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}
