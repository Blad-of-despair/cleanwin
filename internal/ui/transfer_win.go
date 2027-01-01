//go:build windows

package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"cleanwin/internal/fileops"
	"cleanwin/internal/report"
)

// Win32 message & style constants.
const (
	wsOverlapped   = 0x00000000
	wsCaption      = 0x00C00000
	wsSysMenu      = 0x00080000
	wsMinimizeBox  = 0x00020000
	wsVisible      = 0x10000000
	wsChild        = 0x40000000
	wsTabStop      = 0x00010000
	wsBorder       = 0x00800000
	wsVScroll      = 0x00200000
	wsExClientEdge = 0x00000200
	wsExAcceptFile = 0x00000010

	esAutoHScroll = 0x0080

	bsPushButton    = 0x00000000
	bsDefPushButton = 0x00000001
	bsAutoCheckBox  = 0x00000003

	cbsDropDownList = 0x0003

	ssLeft = 0x0000

	pbsSmooth = 0x01

	wmDestroy     = 0x0002
	wmClose       = 0x0010
	wmSetFont     = 0x0030
	wmCommand     = 0x0111
	wmDropFiles   = 0x0233
	wmAppProgress = 0x8001
	wmAppDone     = 0x8002

	bmGetCheck = 0x00F0
	bmSetCheck = 0x00F1
	bstChecked = 1

	cbAddString = 0x0143
	cbGetCurSel = 0x0147
	cbSetCurSel = 0x014E

	pbmSetPos     = 0x0402
	pbmSetRange32 = 0x0406

	swShow      = 5
	colorBtnFac = 15
	idcArrow    = 32512
	cwUseDef    = 0x80000000

	mbOK          = 0x00000000
	mbYesNo       = 0x00000004
	mbIconWarning = 0x00000030
	mbIconError   = 0x00000010
	idYes         = 6

	iccProgressClass = 0x00000020

	bifReturnOnlyFSDirs = 0x0001
	bifNewDialogStyle   = 0x0040

	ofnFileMustExist = 0x00001000
	ofnPathMustExist = 0x00000800
	ofnNoChangeDir   = 0x00000008

	logPixelSY = 90
	fwNormal   = 400
	fwSemiBold = 600
	fwBold     = 700
)

// Control IDs.
const (
	idSrcEdit       = 101
	idSrcBrowseDir  = 102
	idSrcBrowseFile = 103
	idDstEdit       = 104
	idDstBrowseDir  = 105
	idModeCombo     = 106
	idConflictCombo = 107
	idWorkersCombo  = 108
	idVerifyCheck   = 109
	idProgressBar   = 110
	idStatusLabel   = 111
	idStartBtn      = 112
	idCancelBtn     = 113
	idEngineCombo   = 114
)

var (
	modUser32   = windows.NewLazySystemDLL("user32.dll")
	modKernel32 = windows.NewLazySystemDLL("kernel32.dll")
	modGdi32    = windows.NewLazySystemDLL("gdi32.dll")
	modComctl32 = windows.NewLazySystemDLL("comctl32.dll")
	modShell32  = windows.NewLazySystemDLL("shell32.dll")
	modOle32    = windows.NewLazySystemDLL("ole32.dll")
	modComdlg32 = windows.NewLazySystemDLL("comdlg32.dll")

	procGetModuleHandleW    = modKernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW    = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW     = modUser32.NewProc("CreateWindowExW")
	procDefWindowProcW      = modUser32.NewProc("DefWindowProcW")
	procGetMessageW         = modUser32.NewProc("GetMessageW")
	procTranslateMessage    = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW    = modUser32.NewProc("DispatchMessageW")
	procPostMessageW        = modUser32.NewProc("PostMessageW")
	procPostQuitMessage     = modUser32.NewProc("PostQuitMessage")
	procSendMessageW        = modUser32.NewProc("SendMessageW")
	procSetWindowTextW      = modUser32.NewProc("SetWindowTextW")
	procGetWindowTextLenW   = modUser32.NewProc("GetWindowTextLengthW")
	procGetWindowTextW      = modUser32.NewProc("GetWindowTextW")
	procEnableWindow        = modUser32.NewProc("EnableWindow")
	procShowWindow          = modUser32.NewProc("ShowWindow")
	procUpdateWindow        = modUser32.NewProc("UpdateWindow")
	procDestroyWindow       = modUser32.NewProc("DestroyWindow")
	procMessageBoxW         = modUser32.NewProc("MessageBoxW")
	procLoadCursorW         = modUser32.NewProc("LoadCursorW")
	procGetDC               = modUser32.NewProc("GetDC")
	procReleaseDC           = modUser32.NewProc("ReleaseDC")
	procSetProcessDPIAware  = modUser32.NewProc("SetProcessDPIAware")
	procCreateFontW         = modGdi32.NewProc("CreateFontW")
	procDeleteObject        = modGdi32.NewProc("DeleteObject")
	procGetDeviceCaps       = modGdi32.NewProc("GetDeviceCaps")
	procInitCommonControls  = modComctl32.NewProc("InitCommonControlsEx")
	procSHBrowseForFolderW  = modShell32.NewProc("SHBrowseForFolderW")
	procSHGetPathFromIDList = modShell32.NewProc("SHGetPathFromIDListW")
	procDragAcceptFiles     = modShell32.NewProc("DragAcceptFiles")
	procDragQueryFileW      = modShell32.NewProc("DragQueryFileW")
	procDragFinish          = modShell32.NewProc("DragFinish")
	procCoInitializeEx      = modOle32.NewProc("CoInitializeEx")
	procCoTaskMemFree       = modOle32.NewProc("CoTaskMemFree")
	procGetOpenFileNameW    = modComdlg32.NewProc("GetOpenFileNameW")
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type point struct {
	x, y int32
}

type msgStruct struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
}

type initCommonControlsEx struct {
	dwSize uint32
	dwICC  uint32
}

type browseInfoW struct {
	hwndOwner      uintptr
	pidlRoot       uintptr
	pszDisplayName *uint16
	lpszTitle      *uint16
	ulFlags        uint32
	lpfn           uintptr
	lParam         uintptr
	iImage         int32
}

type openFileNameW struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        uintptr
	dwReserved        uint32
	flagsEx           uint32
}

type transferApp struct {
	hwnd          uintptr
	dpi           int
	fontNormal    uintptr
	fontBold      uintptr
	fontTitle     uintptr
	srcEdit       uintptr
	srcBrowseDir  uintptr
	srcBrowseFile uintptr
	dstEdit       uintptr
	dstBrowseDir  uintptr
	modeCombo     uintptr
	conflictCombo uintptr
	workersCombo  uintptr
	engineCombo   uintptr
	verifyCheck   uintptr
	progressBar   uintptr
	statusLabel   uintptr
	startBtn      uintptr
	cancelBtn     uintptr

	mu         sync.Mutex
	running    bool
	cancelFunc context.CancelFunc
	lastProg   fileops.TransferProgress
	lastReport fileops.TransferReport
	lastErr    error
}

var (
	activeApp  *transferApp
	wndProcPtr = syscall.NewCallback(transferWndProc)
)

// RunTransferWindow launches the native Win32 fast file transfer window and blocks until closed.
func RunTransferWindow() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	_, _, _ = procSetProcessDPIAware.Call()
	_, _, _ = procCoInitializeEx.Call(0, 2) // COINIT_APARTMENTTHREADED

	icc := initCommonControlsEx{
		dwSize: uint32(unsafe.Sizeof(initCommonControlsEx{})),
		dwICC:  iccProgressClass,
	}
	_, _, _ = procInitCommonControls.Call(uintptr(unsafe.Pointer(&icc)))

	hInst, _, _ := procGetModuleHandleW.Call(0)
	cursor, _, _ := procLoadCursorW.Call(0, idcArrow)

	className := u16("CleanWinTransferWindow")
	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   wndProcPtr,
		hInstance:     hInst,
		hCursor:       cursor,
		hbrBackground: colorBtnFac + 1,
		lpszClassName: className,
	}
	if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return fmt.Errorf("RegisterClassExW failed: %w", err)
	}

	dpi := 96
	if hdc, _, _ := procGetDC.Call(0); hdc != 0 {
		if d, _, _ := procGetDeviceCaps.Call(hdc, logPixelSY); d > 0 {
			dpi = int(d)
		}
		_, _, _ = procReleaseDC.Call(0, hdc)
	}

	app := &transferApp{dpi: dpi}
	activeApp = app

	winW := app.scale(660)
	winH := app.scale(405)
	style := uintptr(wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox | wsVisible)

	hwnd, _, err := procCreateWindowExW.Call(
		wsExAcceptFile,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(u16("CleanWin Fast Transfer"))),
		style,
		cwUseDef, cwUseDef,
		uintptr(winW), uintptr(winH),
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW failed: %w", err)
	}
	app.hwnd = hwnd
	app.createFonts()
	app.createControls(hInst)
	_, _, _ = procDragAcceptFiles.Call(hwnd, 1)
	_, _, _ = procShowWindow.Call(hwnd, swShow)
	_, _, _ = procUpdateWindow.Call(hwnd)

	var m msgStruct
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	app.cleanupFonts()
	activeApp = nil
	return nil
}

func (a *transferApp) scale(px int) int {
	return (px * a.dpi) / 96
}

func (a *transferApp) makeFont(ptSize int, weight int) uintptr {
	height := -((ptSize * a.dpi) / 72)
	h, _, _ := procCreateFontW.Call(
		uintptr(int32(height)), 0, 0, 0,
		uintptr(weight),
		0, 0, 0, 1, 0, 0, 5, 0,
		uintptr(unsafe.Pointer(u16("Segoe UI"))),
	)
	return h
}

func (a *transferApp) createFonts() {
	a.fontTitle = a.makeFont(13, fwBold)
	a.fontBold = a.makeFont(9, fwSemiBold)
	a.fontNormal = a.makeFont(9, fwNormal)
}

func (a *transferApp) cleanupFonts() {
	for _, f := range []uintptr{a.fontTitle, a.fontBold, a.fontNormal} {
		if f != 0 {
			_, _, _ = procDeleteObject.Call(f)
		}
	}
}

func (a *transferApp) ctrl(hInst uintptr, exStyle uint32, class, text string, style uint32, x, y, w, h int, id uintptr, font uintptr) uintptr {
	hwnd, _, _ := procCreateWindowExW.Call(
		uintptr(exStyle),
		uintptr(unsafe.Pointer(u16(class))),
		uintptr(unsafe.Pointer(u16(text))),
		uintptr(wsChild|wsVisible|style),
		uintptr(a.scale(x)), uintptr(a.scale(y)),
		uintptr(a.scale(w)), uintptr(a.scale(h)),
		a.hwnd, id, hInst, 0,
	)
	if hwnd != 0 && font != 0 {
		_, _, _ = procSendMessageW.Call(hwnd, wmSetFont, font, 1)
	}
	return hwnd
}

func (a *transferApp) createControls(hInst uintptr) {
	// Header
	a.ctrl(hInst, 0, "STATIC", "CleanWin Fast Transfer", ssLeft, 22, 16, 400, 26, 0, a.fontTitle)
	a.ctrl(hInst, 0, "STATIC", "Multi-threaded Win32 copy / move engine (drag & drop supported)", ssLeft, 22, 42, 520, 20, 0, a.fontNormal)

	// Source row
	a.ctrl(hInst, 0, "STATIC", "Source (file or folder):", ssLeft, 22, 74, 220, 18, 0, a.fontBold)
	a.srcEdit = a.ctrl(hInst, wsExClientEdge, "EDIT", "", esAutoHScroll|wsTabStop|wsBorder, 22, 95, 425, 26, idSrcEdit, a.fontNormal)
	a.srcBrowseDir = a.ctrl(hInst, 0, "BUTTON", "Folder...", bsPushButton|wsTabStop, 455, 94, 82, 28, idSrcBrowseDir, a.fontNormal)
	a.srcBrowseFile = a.ctrl(hInst, 0, "BUTTON", "File...", bsPushButton|wsTabStop, 543, 94, 72, 28, idSrcBrowseFile, a.fontNormal)

	// Destination row
	a.ctrl(hInst, 0, "STATIC", "Destination folder:", ssLeft, 22, 134, 220, 18, 0, a.fontBold)
	a.dstEdit = a.ctrl(hInst, wsExClientEdge, "EDIT", "", esAutoHScroll|wsTabStop|wsBorder, 22, 155, 425, 26, idDstEdit, a.fontNormal)
	a.dstBrowseDir = a.ctrl(hInst, 0, "BUTTON", "Folder...", bsPushButton|wsTabStop, 455, 154, 160, 28, idDstBrowseDir, a.fontNormal)

	// Options row
	a.ctrl(hInst, 0, "STATIC", "Mode", ssLeft, 22, 198, 70, 18, 0, a.fontBold)
	a.modeCombo = a.ctrl(hInst, 0, "COMBOBOX", "", cbsDropDownList|wsTabStop|wsVScroll, 22, 218, 86, 120, idModeCombo, a.fontNormal)
	addComboItem(a.modeCombo, "Copy")
	addComboItem(a.modeCombo, "Move")
	setComboSel(a.modeCombo, 0)

	a.ctrl(hInst, 0, "STATIC", "Engine", ssLeft, 118, 198, 120, 18, 0, a.fontBold)
	a.engineCombo = a.ctrl(hInst, 0, "COMBOBOX", "", cbsDropDownList|wsTabStop|wsVScroll, 118, 218, 126, 120, idEngineCombo, a.fontNormal)
	addComboItem(a.engineCombo, "Win32 Parallel")
	addComboItem(a.engineCombo, "Robocopy MT")
	setComboSel(a.engineCombo, 0)

	a.ctrl(hInst, 0, "STATIC", "If file exists", ssLeft, 254, 198, 120, 18, 0, a.fontBold)
	a.conflictCombo = a.ctrl(hInst, 0, "COMBOBOX", "", cbsDropDownList|wsTabStop|wsVScroll, 254, 218, 128, 140, idConflictCombo, a.fontNormal)
	addComboItem(a.conflictCombo, "Skip existing")
	addComboItem(a.conflictCombo, "Overwrite")
	addComboItem(a.conflictCombo, "Auto-rename")
	setComboSel(a.conflictCombo, 0)

	a.ctrl(hInst, 0, "STATIC", "Workers", ssLeft, 392, 198, 90, 18, 0, a.fontBold)
	a.workersCombo = a.ctrl(hInst, 0, "COMBOBOX", "", cbsDropDownList|wsTabStop|wsVScroll, 392, 218, 102, 160, idWorkersCombo, a.fontNormal)
	addComboItem(a.workersCombo, "Auto (8-16)")
	addComboItem(a.workersCombo, "4")
	addComboItem(a.workersCombo, "8")
	addComboItem(a.workersCombo, "16")
	addComboItem(a.workersCombo, "32")
	setComboSel(a.workersCombo, 0)

	a.verifyCheck = a.ctrl(hInst, 0, "BUTTON", "Verify SHA-256", bsAutoCheckBox|wsTabStop, 504, 220, 120, 24, idVerifyCheck, a.fontNormal)

	// Progress & status
	a.progressBar = a.ctrl(hInst, 0, "msctls_progress32", "", pbsSmooth, 22, 260, 593, 20, idProgressBar, 0)
	_, _, _ = procSendMessageW.Call(a.progressBar, pbmSetRange32, 0, 1000)

	a.statusLabel = a.ctrl(hInst, 0, "STATIC", "Ready. Pick a source and destination to start.", ssLeft, 22, 288, 593, 22, idStatusLabel, a.fontNormal)

	// Action buttons
	a.startBtn = a.ctrl(hInst, 0, "BUTTON", "Start Transfer", bsDefPushButton|wsTabStop, 345, 320, 150, 32, idStartBtn, a.fontBold)
	a.cancelBtn = a.ctrl(hInst, 0, "BUTTON", "Cancel", bsPushButton|wsTabStop, 505, 320, 110, 32, idCancelBtn, a.fontNormal)
	enableCtrl(a.cancelBtn, false)
}

func transferWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	app := activeApp
	if app == nil {
		r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
		return r
	}

	switch msg {
	case wmCommand:
		id := int(wParam & 0xFFFF)
		switch id {
		case idSrcBrowseDir:
			if p := pickFolder(hwnd, "Select source folder"); p != "" {
				setText(app.srcEdit, p)
			}
		case idSrcBrowseFile:
			if p := pickFile(hwnd, "Select source file"); p != "" {
				setText(app.srcEdit, p)
			}
		case idDstBrowseDir:
			if p := pickFolder(hwnd, "Select destination folder"); p != "" {
				setText(app.dstEdit, p)
			}
		case idStartBtn:
			app.startTransfer()
		case idCancelBtn:
			app.cancelTransfer()
		}
		return 0

	case wmDropFiles:
		var buf [1024]uint16
		n, _, _ := procDragQueryFileW.Call(wParam, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		_, _, _ = procDragFinish.Call(wParam)
		if n > 0 {
			dropped := syscall.UTF16ToString(buf[:n])
			curSrc := strings.TrimSpace(getText(app.srcEdit))
			if curSrc == "" {
				setText(app.srcEdit, dropped)
			} else if fi, err := os.Stat(dropped); err == nil && fi.IsDir() {
				setText(app.dstEdit, dropped)
			} else {
				setText(app.srcEdit, dropped)
			}
		}
		return 0

	case wmAppProgress:
		app.mu.Lock()
		p := app.lastProg
		app.mu.Unlock()
		if p.TotalBytes > 0 {
			pct := int((p.BytesDone * 1000) / p.TotalBytes)
			if pct > 1000 {
				pct = 1000
			}
			_, _, _ = procSendMessageW.Call(app.progressBar, pbmSetPos, uintptr(pct), 0)
		} else if p.TotalFiles > 0 {
			pct := int((p.FilesDone * 1000) / p.TotalFiles)
			_, _, _ = procSendMessageW.Call(app.progressBar, pbmSetPos, uintptr(pct), 0)
		}
		status := fmt.Sprintf("Transferring %d/%d files | %s / %s | %s/s | ETA %s",
			p.FilesDone, p.TotalFiles,
			report.FormatBytes(p.BytesDone), report.FormatBytes(p.TotalBytes),
			report.FormatBytes(uint64(p.BytesPerSec)), report.FormatDuration(p.ETA))
		setText(app.statusLabel, status)
		return 0

	case wmAppDone:
		app.mu.Lock()
		rep := app.lastReport
		err := app.lastErr
		app.running = false
		app.cancelFunc = nil
		app.mu.Unlock()
		app.setBusy(false)

		if err != nil {
			if err == context.Canceled {
				setText(app.statusLabel, "Transfer cancelled.")
			} else {
				setText(app.statusLabel, "Error: "+err.Error())
				msgBox(hwnd, "Transfer Failed", err.Error(), mbOK|mbIconError)
			}
			return 0
		}

		_, _, _ = procSendMessageW.Call(app.progressBar, pbmSetPos, 1000, 0)
		summary := fmt.Sprintf("Done (%s): %d files (%s) at %s/s in %.2fs",
			rep.Mode, rep.FilesCopied, report.FormatBytes(rep.BytesCopied),
			report.FormatBytes(uint64(rep.AvgBytesPerS)), float64(rep.ElapsedMs)/1000.0)
		if rep.FilesSkipped > 0 {
			summary += fmt.Sprintf(" | %d skipped", rep.FilesSkipped)
		}
		if rep.FilesFailed > 0 {
			summary += fmt.Sprintf(" | %d failed", rep.FilesFailed)
		}
		setText(app.statusLabel, summary)
		return 0

	case wmClose:
		app.mu.Lock()
		isRunning := app.running
		app.mu.Unlock()
		if isRunning {
			res := msgBox(hwnd, "Transfer In Progress", "A transfer is still running. Cancel it and close?", mbYesNo|mbIconWarning)
			if res != idYes {
				return 0
			}
			app.cancelTransfer()
		}
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0

	case wmDestroy:
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}

	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

func (a *transferApp) startTransfer() {
	src := strings.Trim(strings.TrimSpace(getText(a.srcEdit)), `"`)
	dst := strings.Trim(strings.TrimSpace(getText(a.dstEdit)), `"`)
	if src == "" || dst == "" {
		msgBox(a.hwnd, "Missing Path", "Please enter both a source and a destination path.", mbOK|mbIconWarning)
		return
	}
	if _, err := os.Stat(src); err != nil {
		msgBox(a.hwnd, "Invalid Source", fmt.Sprintf("Source path does not exist or cannot be read:\n%s", src), mbOK|mbIconError)
		return
	}

	// If copying/moving a folder into an existing directory with a different name, copy into dst\<srcBase>.
	if fi, err := os.Stat(src); err == nil && fi.IsDir() {
		if di, dErr := os.Stat(dst); dErr == nil && di.IsDir() {
			base := filepath.Base(filepath.Clean(src))
			if !strings.EqualFold(filepath.Base(filepath.Clean(dst)), base) {
				dst = filepath.Join(dst, base)
			}
		}
	}

	move := getComboSel(a.modeCombo) == 1
	engine := "win32"
	if getComboSel(a.engineCombo) == 1 {
		engine = "robocopy"
	}
	conflict := fileops.ConflictSkip
	switch getComboSel(a.conflictCombo) {
	case 1:
		conflict = fileops.ConflictOverwrite
	case 2:
		conflict = fileops.ConflictRename
	}
	workers := 0
	switch getComboSel(a.workersCombo) {
	case 1:
		workers = 4
	case 2:
		workers = 8
	case 3:
		workers = 16
	case 4:
		workers = 32
	}
	verify := isChecked(a.verifyCheck)

	ctx, cancel := context.WithCancel(context.Background())
	a.mu.Lock()
	a.running = true
	a.cancelFunc = cancel
	a.mu.Unlock()

	a.setBusy(true)
	_, _, _ = procSendMessageW.Call(a.progressBar, pbmSetPos, 0, 0)
	if engine == "robocopy" && !verify && conflict != fileops.ConflictRename {
		setText(a.statusLabel, "Running native Windows robocopy /MT engine...")
	} else {
		setText(a.statusLabel, "Scanning source and starting transfer...")
	}

	go func() {
		rep, err := fileops.Transfer(ctx, src, dst, fileops.TransferOptions{
			Engine:       engine,
			Move:         move,
			Workers:      workers,
			Conflict:     conflict,
			Verify:       verify,
			PreserveTime: true,
			Progress: func(p fileops.TransferProgress) {
				a.mu.Lock()
				a.lastProg = p
				a.mu.Unlock()
				_, _, _ = procPostMessageW.Call(a.hwnd, wmAppProgress, 0, 0)
			},
		})
		a.mu.Lock()
		a.lastReport = rep
		a.lastErr = err
		a.mu.Unlock()
		_, _, _ = procPostMessageW.Call(a.hwnd, wmAppDone, 0, 0)
	}()
}

func (a *transferApp) cancelTransfer() {
	a.mu.Lock()
	if a.cancelFunc != nil {
		a.cancelFunc()
	}
	a.mu.Unlock()
	setText(a.statusLabel, "Cancelling...")
}

func (a *transferApp) setBusy(busy bool) {
	enableCtrl(a.startBtn, !busy)
	enableCtrl(a.srcEdit, !busy)
	enableCtrl(a.dstEdit, !busy)
	enableCtrl(a.srcBrowseDir, !busy)
	enableCtrl(a.srcBrowseFile, !busy)
	enableCtrl(a.dstBrowseDir, !busy)
	enableCtrl(a.modeCombo, !busy)
	enableCtrl(a.engineCombo, !busy)
	enableCtrl(a.conflictCombo, !busy)
	enableCtrl(a.workersCombo, !busy)
	enableCtrl(a.verifyCheck, !busy)
	enableCtrl(a.cancelBtn, busy)
}

func pickFolder(owner uintptr, title string) string {
	var display [260]uint16
	bi := browseInfoW{
		hwndOwner:      owner,
		pszDisplayName: &display[0],
		lpszTitle:      u16(title),
		ulFlags:        bifReturnOnlyFSDirs | bifNewDialogStyle,
	}
	pidl, _, _ := procSHBrowseForFolderW.Call(uintptr(unsafe.Pointer(&bi)))
	if pidl == 0 {
		return ""
	}
	defer procCoTaskMemFree.Call(pidl)
	var pathBuf [1024]uint16
	ok, _, _ := procSHGetPathFromIDList.Call(pidl, uintptr(unsafe.Pointer(&pathBuf[0])))
	if ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(pathBuf[:])
}

func pickFile(owner uintptr, title string) string {
	var fileBuf [1024]uint16
	filter := []uint16{'A', 'l', 'l', ' ', 'F', 'i', 'l', 'e', 's', 0, '*', '.', '*', 0, 0}
	ofn := openFileNameW{
		lStructSize: uint32(unsafe.Sizeof(openFileNameW{})),
		hwndOwner:   owner,
		lpstrFilter: &filter[0],
		lpstrFile:   &fileBuf[0],
		nMaxFile:    uint32(len(fileBuf)),
		lpstrTitle:  u16(title),
		flags:       ofnFileMustExist | ofnPathMustExist | ofnNoChangeDir,
	}
	ok, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(fileBuf[:])
}

func addComboItem(hwnd uintptr, s string) {
	_, _, _ = procSendMessageW.Call(hwnd, cbAddString, 0, uintptr(unsafe.Pointer(u16(s))))
}

func setComboSel(hwnd uintptr, idx int) {
	_, _, _ = procSendMessageW.Call(hwnd, cbSetCurSel, uintptr(idx), 0)
}

func getComboSel(hwnd uintptr) int {
	r, _, _ := procSendMessageW.Call(hwnd, cbGetCurSel, 0, 0)
	return int(int32(r))
}

func isChecked(hwnd uintptr) bool {
	r, _, _ := procSendMessageW.Call(hwnd, bmGetCheck, 0, 0)
	return r == bstChecked
}

func enableCtrl(hwnd uintptr, en bool) {
	v := uintptr(0)
	if en {
		v = 1
	}
	_, _, _ = procEnableWindow.Call(hwnd, v)
}

func setText(hwnd uintptr, s string) {
	_, _, _ = procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(u16(s))))
}

func getText(hwnd uintptr) string {
	n, _, _ := procGetWindowTextLenW.Call(hwnd)
	if n == 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	_, _, _ = procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), n+1)
	return syscall.UTF16ToString(buf)
}

func msgBox(owner uintptr, title, text string, flags uintptr) int {
	r, _, _ := procMessageBoxW.Call(owner, uintptr(unsafe.Pointer(u16(text))), uintptr(unsafe.Pointer(u16(title))), flags)
	return int(r)
}

func u16(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		p, _ = syscall.UTF16PtrFromString("")
	}
	return p
}
