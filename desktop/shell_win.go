//go:build windows

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"cleanwin/internal/cleaner"
	"cleanwin/internal/scanner"
)

const (
	seeMaskInvokeIDList = 0x0000000C
	maxEditableBytes    = 2 * 1024 * 1024 // 2 MB
)

var (
	procShellExecuteExW = shell32App.NewProc("ShellExecuteExW")
	mprDLL              = windows.NewLazySystemDLL("mpr.dll")
	procWNetGetConnW    = mprDLL.NewProc("WNetGetConnectionW")
)

type shellExecuteInfoW struct {
	cbSize       uint32
	fMask        uint32
	hwnd         uintptr
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     uintptr
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    uintptr
	dwHotKey     uint32
	hIconOrMon   uintptr
	hProcess     uintptr
}

// ShellDevice represents a non-drive-letter entry in Windows "This PC"
// (connected MTP phones, tablets, cameras, network location shortcuts).
type ShellDevice struct {
	Name      string `json:"name"`
	Type      string `json:"type"`
	Path      string `json:"path"`
	Kind      string `json:"kind"` // "phone", "network", "virtual"
	IsFolder  bool   `json:"is_folder"`
	OpenLocal bool   `json:"open_local"` // true if Path is a regular local directory
}

// ItemProperties returns detailed metadata for an inline Properties panel.
type ItemProperties struct {
	Name       string   `json:"name"`
	Path       string   `json:"path"`
	Parent     string   `json:"parent"`
	IsDir      bool     `json:"is_dir"`
	Size       uint64   `json:"size_bytes"`
	FileCount  uint64   `json:"file_count"`
	DirCount   uint64   `json:"dir_count"`
	CreatedMs  int64    `json:"created_ms"`
	ModifiedMs int64    `json:"modified_ms"`
	Attrs      []string `json:"attrs"`
}

// TextFileContent carries a file read for inline Edit mode.
type TextFileContent struct {
	Path    string `json:"path"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Size    int    `json:"size_bytes"`
}

// ListShellDevices returns the cached portable/MTP device list immediately.
// Use RefreshDrives(true) to trigger a background rescan via Shell.Application.
func (a *App) ListShellDevices() []ShellDevice {
	a.cacheMu.RLock()
	cached := a.devicesCache
	ready := a.devicesLoaded
	a.cacheMu.RUnlock()
	if ready {
		return cached
	}
	return a.fetchShellDevices(a.bgCtx)
}

func (a *App) fetchShellDevices(parent context.Context) []ShellDevice {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()

	script := `[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; $sh = New-Object -ComObject Shell.Application; $pc = $sh.Namespace(17); $pc.Items() | Where-Object { -not ($_.Path -match '^[A-Za-z]:\\$') } | ForEach-Object { [PSCustomObject]@{ Name=[string]$_.Name; Type=[string]$_.Type; Path=[string]$_.Path; IsFolder=[bool]$_.IsFolder } } | ConvertTo-Json -Compress`
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	raw, err := cmd.Output()
	if err != nil || len(raw) == 0 {
		return nil
	}

	type rawDev struct {
		Name     string `json:"Name"`
		Type     string `json:"Type"`
		Path     string `json:"Path"`
		IsFolder bool   `json:"IsFolder"`
	}
	trimmed := strings.TrimSpace(string(raw))
	var items []rawDev
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &items); err != nil {
			return nil
		}
	} else if strings.HasPrefix(trimmed, "{") {
		var single rawDev
		if err := json.Unmarshal([]byte(trimmed), &single); err != nil {
			return nil
		}
		items = []rawDev{single}
	}

	out := make([]ShellDevice, 0, len(items))
	for _, it := range items {
		if it.Name == "" || it.Path == "" {
			continue
		}
		lowerType := strings.ToLower(it.Type)
		lowerPath := strings.ToLower(it.Path)
		kind := "virtual"
		switch {
		case strings.Contains(lowerType, "phone") || strings.Contains(lowerType, "mobile") || strings.Contains(lowerType, "portable") || strings.Contains(lowerType, "camera") || strings.Contains(lowerType, "media player") || strings.Contains(lowerType, "mtp") || strings.Contains(lowerPath, `\\?\usb#`) || strings.Contains(lowerPath, `\\?\wpdbusenumroot#`) || strings.Contains(lowerPath, "{6ac27878-a6fa-4155-ba85-f98f491d4f33}"):
			kind = "phone"
			if strings.TrimSpace(it.Type) == "" {
				it.Type = "Portable Device (MTP)"
			}
		case strings.Contains(lowerType, "network") || strings.Contains(lowerPath, "network shortcuts"):
			kind = "network"
		}
		openLocal := false
		if len(it.Path) >= 3 && it.Path[1] == ':' && it.Path[2] == '\\' {
			if fi, sErr := os.Stat(it.Path); sErr == nil && fi.IsDir() {
				openLocal = true
			}
		}
		out = append(out, ShellDevice{
			Name:      it.Name,
			Type:      it.Type,
			Path:      it.Path,
			Kind:      kind,
			IsFolder:  it.IsFolder,
			OpenLocal: openLocal,
		})
	}
	return out
}

// ListShellFolder browses inside an MTP/WPD phone or virtual Shell folder path.
// Uses direct Namespace resolution first and falls back to walking from This PC (Namespace(17))
// via GetFolder, which is required for MTP/WPD USB GUID paths and nested phone subfolders.
func (a *App) ListShellFolder(shellPath string) ([]scanner.DirItem, error) {
	parent := a.bgCtx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()

	// Safely escape single quotes for PowerShell single-quoted string literal.
	escaped := strings.ReplaceAll(shellPath, "'", "''")
	script := fmt.Sprintf(`[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$target = '%s'
$sh = New-Object -ComObject Shell.Application
$f = $sh.Namespace($target)
if ($null -eq $f) {
  $cur = $sh.Namespace(17)
  for ($depth = 0; $depth -lt 24 -and $null -ne $cur; $depth++) {
    $matched = $null
    foreach ($it in @($cur.Items())) {
      $p = [string]$it.Path
      if ([string]::Equals($p, $target, [System.StringComparison]::OrdinalIgnoreCase)) {
        $f = $it.GetFolder
        break
      }
      if ($p.Length -gt 0 -and $target.StartsWith($p, [System.StringComparison]::OrdinalIgnoreCase)) {
        if ($null -eq $matched -or $p.Length -gt ([string]$matched.Path).Length) {
          $matched = $it
        }
      }
    }
    if ($null -ne $f -or $null -eq $matched) { break }
    $cur = $matched.GetFolder
  }
}
if ($null -eq $f) { exit 2 }
@($f.Items()) | ForEach-Object {
  $sz = 0
  try { $sz = [int64]$_.Size } catch { $sz = 0 }
  [PSCustomObject]@{ Name=[string]$_.Name; Path=[string]$_.Path; IsDir=[bool]$_.IsFolder; Size=$sz; Type=[string]$_.Type }
} | ConvertTo-Json -Compress`, escaped)
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	raw, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("cannot open device storage (check that phone is unlocked and set to File Transfer / MTP)")
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return []scanner.DirItem{}, nil
	}

	type rawItem struct {
		Name  string `json:"Name"`
		Path  string `json:"Path"`
		IsDir bool   `json:"IsDir"`
		Size  int64  `json:"Size"`
		Type  string `json:"Type"`
	}
	var list []rawItem
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
			return nil, err
		}
	} else if strings.HasPrefix(trimmed, "{") {
		var single rawItem
		if err := json.Unmarshal([]byte(trimmed), &single); err != nil {
			return nil, err
		}
		list = []rawItem{single}
	}

	out := make([]scanner.DirItem, 0, len(list))
	for _, it := range list {
		ext := ""
		if !it.IsDir {
			ext = strings.ToLower(filepath.Ext(it.Name))
		}
		var sz uint64
		if it.Size > 0 {
			sz = uint64(it.Size)
		}
		out = append(out, scanner.DirItem{
			Name:  it.Name,
			Path:  it.Path,
			IsDir: it.IsDir,
			Size:  sz,
			Ext:   ext,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// OpenInExplorer opens a folder or MTP shell device directly in Windows File Explorer.
func (a *App) OpenInExplorer(path string) error {
	cmd := exec.Command("explorer.exe", path)
	return cmd.Start()
}

// OpenWithDialog opens the native Windows "Open with..." dialog for a file.
func (a *App) OpenWithDialog(path string) error {
	clean := filepath.Clean(path)
	cmd := exec.Command("rundll32.exe", "shell32.dll,OpenAs_RunDLL", clean)
	return cmd.Start()
}

// OpenNativeProperties launches the real Windows native Properties dialog.
func (a *App) OpenNativeProperties(path string) error {
	clean := filepath.Clean(path)
	verb, _ := windows.UTF16PtrFromString("properties")
	filePtr, err := windows.UTF16PtrFromString(clean)
	if err != nil {
		return err
	}
	sei := shellExecuteInfoW{
		cbSize: uint32(unsafe.Sizeof(shellExecuteInfoW{})),
		fMask:  seeMaskInvokeIDList,
		lpVerb: verb,
		lpFile: filePtr,
		nShow:  1,
	}
	r, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	if r == 0 {
		return fmt.Errorf("failed to open Windows Properties: %v", callErr)
	}
	return nil
}

// OpenTerminal opens Windows Terminal (falling back to cmd.exe) in the given directory.
func (a *App) OpenTerminal(dir string) error {
	clean := filepath.Clean(dir)
	if blocked, reason := cleaner.IsAdminOnlyPath(clean); blocked && !a.isElevated() {
		return fmt.Errorf("ADMIN_REQUIRED: Administrator permission is required to open terminal in %s", reason)
	}
	if wt, err := exec.LookPath("wt.exe"); err == nil {
		return exec.Command(wt, "-d", clean).Start()
	}
	return exec.Command("cmd.exe", "/C", "start", "cmd.exe", "/K", "cd", "/d", clean).Start()
}

// GetProperties computes inline metadata (including recursive folder size via MeasureDir).
func (a *App) GetProperties(path string) (ItemProperties, error) {
	clean := filepath.Clean(path)
	fi, err := os.Lstat(clean)
	if err != nil {
		return ItemProperties{}, err
	}
	p := ItemProperties{
		Name:       fi.Name(),
		Path:       clean,
		Parent:     filepath.Dir(clean),
		IsDir:      fi.IsDir(),
		Size:       uint64(fi.Size()),
		ModifiedMs: fi.ModTime().UnixMilli(),
	}
	if p.Name == "" || p.Name == `.` {
		p.Name = clean
	}

	ptr, err := windows.UTF16PtrFromString(clean)
	if err == nil {
		var fad windows.Win32FileAttributeData
		if gErr := windows.GetFileAttributesEx(ptr, windows.GetFileExInfoStandard, (*byte)(unsafe.Pointer(&fad))); gErr == nil {
			p.CreatedMs = fad.CreationTime.Nanoseconds() / 1e6
			at := fad.FileAttributes
			if at&windows.FILE_ATTRIBUTE_HIDDEN != 0 {
				p.Attrs = append(p.Attrs, "Hidden")
			}
			if at&windows.FILE_ATTRIBUTE_READONLY != 0 {
				p.Attrs = append(p.Attrs, "Read-only")
			}
			if at&windows.FILE_ATTRIBUTE_SYSTEM != 0 {
				p.Attrs = append(p.Attrs, "System")
			}
			if at&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
				p.Attrs = append(p.Attrs, "Link/Junction")
			}
			if at&windows.FILE_ATTRIBUTE_ARCHIVE != 0 {
				p.Attrs = append(p.Attrs, "Archive")
			}
		}
	}

	if fi.IsDir() {
		if sum, mErr := scanner.MeasureDir(context.Background(), clean, time.Time{}); mErr == nil {
			p.Size = sum.TotalBytes + sum.SkippedBytes
			p.FileCount = sum.FileCount
			p.DirCount = sum.DirCount
		}
	} else {
		p.FileCount = 1
	}
	return p, nil
}

// ComputeFileHash calculates the SHA-256 checksum for a file on demand.
func (a *App) ComputeFileHash(path string) (string, error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ReadTextFile safely loads a UTF-8 text/code file (up to 2 MB) for inline Edit mode.
func (a *App) ReadTextFile(path string) (TextFileContent, error) {
	clean := filepath.Clean(path)
	if blocked, reason := cleaner.IsAdminOnlyPath(clean); blocked && !a.isElevated() {
		return TextFileContent{}, fmt.Errorf("ADMIN_REQUIRED: Administrator permission is required to open %s", reason)
	}
	fi, err := os.Stat(clean)
	if err != nil {
		return TextFileContent{}, err
	}
	if fi.IsDir() {
		return TextFileContent{}, fmt.Errorf("cannot edit a directory")
	}
	if fi.Size() > maxEditableBytes {
		return TextFileContent{}, fmt.Errorf("file is larger than 2 MB (%d bytes) — use Open with... for large files", fi.Size())
	}
	data, err := os.ReadFile(clean)
	if err != nil {
		return TextFileContent{}, err
	}
	probe := data
	if len(probe) > 4096 {
		probe = probe[:4096]
	}
	if bytes.IndexByte(probe, 0) >= 0 {
		return TextFileContent{}, fmt.Errorf("binary file detected — use Open with... instead")
	}
	return TextFileContent{
		Path:    clean,
		Name:    fi.Name(),
		Content: string(data),
		Size:    len(data),
	}, nil
}

// WriteTextFile saves edited text back to disk atomically (temp file + rename).
func (a *App) WriteTextFile(path, content string) error {
	clean := filepath.Clean(path)
	if blocked, reason := cleaner.IsInteractiveProtectedPath(clean); blocked {
		return fmt.Errorf("refusing to modify protected %s", reason)
	}
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(clean); err == nil {
		mode = fi.Mode().Perm()
	}
	tmp := clean + ".cleanwin-tmp"
	if err := os.WriteFile(tmp, []byte(content), mode); err != nil {
		return err
	}
	if err := os.Rename(tmp, clean); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func remoteUNCForDrive(letter string) string {
	locPtr, err := windows.UTF16PtrFromString(strings.ToUpper(letter) + ":")
	if err != nil {
		return ""
	}
	var buf [512]uint16
	size := uint32(len(buf))
	r, _, _ := procWNetGetConnW.Call(uintptr(unsafe.Pointer(locPtr)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r != 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:])
}
