//go:build windows

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"cleanwin/internal/apps"
	"cleanwin/internal/cleaner"
	"cleanwin/internal/fileops"
	"cleanwin/internal/index"
	"cleanwin/internal/rules"
	"cleanwin/internal/scanner"
)

var (
	shell32App       = windows.NewLazySystemDLL("shell32.dll")
	procShellExecute = shell32App.NewProc("ShellExecuteW")
)

// QuickFolder identifies a pinned Windows user directory in the left nav pane.
type QuickFolder struct {
	Label string `json:"label"`
	Path  string `json:"path"`
	Kind  string `json:"kind"`
}

// AppInfo provides startup environment details to the UI.
type AppInfo struct {
	Elevated     bool          `json:"elevated"`
	Username     string        `json:"username"`
	PreferDark   bool          `json:"prefer_dark"`
	QuickFolders []QuickFolder `json:"quick_folders"`
}

// DriveInfo describes one mounted Windows drive plus its cleanwin index state.
type DriveInfo struct {
	Letter       string `json:"letter"`
	Root         string `json:"root"`
	Label        string `json:"label"`
	FileSystem   string `json:"file_system"`
	DriveType    string `json:"drive_type"`
	TotalBytes   uint64 `json:"total_bytes"`
	FreeBytes    uint64 `json:"free_bytes"`
	UsedBytes    uint64 `json:"used_bytes"`
	UsedPct      float64 `json:"used_pct"`
	Indexed         bool   `json:"indexed"`
	IndexFiles      uint64 `json:"index_files"`
	IndexBuiltAt    string `json:"index_built_at,omitempty"`
	SmartIndexed    bool   `json:"smart_indexed"`
	SmartIndexScope string `json:"smart_index_scope,omitempty"`
	SmartIndexFiles uint64 `json:"smart_index_files,omitempty"`
}

// DesktopSearchResult extends SearchResult with index scope and smart refresh metadata.
type DesktopSearchResult struct {
	fileops.SearchResult
	ScopeDir       string `json:"scope_dir,omitempty"`
	IndexScope     string `json:"index_scope"` // "folder", "full", "smart", "personal", "full+smart", "full+personal", "live", "none"
	HasFullIndex   bool   `json:"has_full_index"`
	IsOSDrive      bool   `json:"is_os_drive"`
	LiveMatches    int    `json:"live_matches,omitempty"`
	CanAutoRefresh bool   `json:"can_auto_refresh"`
}

// QuickBloatSummary bundles rule findings and totals for the Clean Up view.
type QuickBloatSummary struct {
	ElapsedMs int64           `json:"elapsed_ms"`
	SafeBytes uint64          `json:"safe_bytes"`
	CacheBytes uint64         `json:"cache_bytes"`
	ReviewBytes uint64        `json:"review_bytes"`
	Findings  []rules.Finding `json:"findings"`
}

// TransferReq configures a copy or move job started from the UI.
type TransferReq struct {
	Sources  []string `json:"sources"`
	DestDir  string   `json:"dest_dir"`
	Move     bool     `json:"move"`
	Engine   string   `json:"engine"`   // "win32" or "robocopy"
	Conflict string   `json:"conflict"` // "skip", "overwrite", "rename"
	Workers  int      `json:"workers"`
	Verify   bool     `json:"verify"`
}

// TransferEvent is emitted over Wails events during active transfers.
type TransferEvent struct {
	ID          string  `json:"id"`
	Label       string  `json:"label"`
	Src         string  `json:"src"`
	Dst         string  `json:"dst"`
	Mode        string  `json:"mode"`
	FilesDone   uint64  `json:"files_done"`
	TotalFiles  uint64  `json:"total_files"`
	BytesDone   uint64  `json:"bytes_done"`
	TotalBytes  uint64  `json:"total_bytes"`
	BytesPerSec float64 `json:"bytes_per_sec"`
	ETASec      float64 `json:"eta_sec"`
	Done        bool    `json:"done"`
	Cancelled   bool    `json:"cancelled,omitempty"`
	Error       string  `json:"error,omitempty"`
	ElapsedMs   int64   `json:"elapsed_ms,omitempty"`
	Skipped     uint64  `json:"skipped,omitempty"`
	Failed      uint64  `json:"failed,omitempty"`
}

// DeleteResult reports per-item outcome from Recycle Bin / permanent delete.
type DeleteResult struct {
	Deleted []string          `json:"deleted"`
	Errors  map[string]string `json:"errors,omitempty"`
}

// AdminCheckResult reports whether a path requires elevation.
type AdminCheckResult struct {
	Required bool   `json:"required"`
	Reason   string `json:"reason,omitempty"`
}

// App holds shared caches, background monitors, and active job cancellation handles for the Wails desktop UI.
type App struct {
	ctx      context.Context
	bgCtx    context.Context
	bgCancel context.CancelFunc

	cacheMu       sync.RWMutex
	drivesCache   []DriveInfo
	drivesLoaded  bool
	devicesCache  []ShellDevice
	devicesLoaded bool
	bloatCache    *QuickBloatSummary
	lastDriveMask uint32

	refreshDrivesCh chan bool

	txVolMu      sync.Mutex
	activeTxVols map[string]int

	mu               sync.Mutex
	trees            map[string]*scanner.Tree // lowercase root -> cached full in-memory tree
	indexing         map[string]bool
	smartLastAttempt map[string]time.Time
	indexCancelMu    sync.Mutex
	indexCancel      context.CancelFunc
	smartMu          sync.RWMutex
	smartIndexes     map[string]*smartIndex // lowercase root -> lightweight startup search index
	transferSeq      int
	transferCanc     map[string]context.CancelFunc
	maximized        bool
}

// NewApp creates the Wails application controller.
func NewApp() *App {
	return &App{
		trees:            make(map[string]*scanner.Tree),
		indexing:         make(map[string]bool),
		smartLastAttempt: make(map[string]time.Time),
		smartIndexes:     make(map[string]*smartIndex),
		transferCanc:     make(map[string]context.CancelFunc),
		activeTxVols:     make(map[string]int),
		refreshDrivesCh:  make(chan bool, 4),
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.bgCtx, a.bgCancel = context.WithCancel(ctx)
	go applyWindowIcon()
	go a.backgroundMonitor()
}

func (a *App) shutdown(_ context.Context) {
	if a.bgCancel != nil {
		a.bgCancel()
	}
}

func volumeKey(path string) string {
	vol := filepath.VolumeName(filepath.Clean(path))
	return strings.ToLower(vol)
}

func (a *App) markVolumeBusy(path string, delta int) {
	k := volumeKey(path)
	if k == "" {
		return
	}
	a.txVolMu.Lock()
	next := a.activeTxVols[k] + delta
	if next <= 0 {
		delete(a.activeTxVols, k)
	} else {
		a.activeTxVols[k] = next
	}
	a.txVolMu.Unlock()
}

func (a *App) isVolumeBusy(path string) bool {
	k := volumeKey(path)
	if k == "" {
		return false
	}
	a.txVolMu.Lock()
	busy := a.activeTxVols[k] > 0
	a.txVolMu.Unlock()
	return busy
}

func (a *App) backgroundMonitor() {
	// 1. Fast drive snapshot first so This PC paints immediately.
	mask, drives := a.fetchDrives()
	a.cacheMu.Lock()
	a.lastDriveMask = mask
	a.drivesCache = drives
	a.drivesLoaded = true
	a.cacheMu.Unlock()
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "drives:updated", drives)
	}

	// 2. Warm portable/MTP devices asynchronously without blocking drives or UI.
	go a.refreshShellDevicesAsync()

	// 3. Smart startup indexing (OS personal folders + fixed data drives, skipping USB/network).
	go a.startSmartStartupIndexing()

	// 4. Warm quick bloat summary asynchronously off the UI critical path.
	go func() {
		if a.bgCtx.Err() != nil {
			return
		}
		if summary, err := a.ScanQuickBloat(); err == nil {
			a.cacheMu.Lock()
			a.bloatCache = &summary
			a.cacheMu.Unlock()
			if a.ctx != nil {
				runtime.EventsEmit(a.ctx, "bloat:updated", summary)
			}
		}
	}()

	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	tickCount := 0
	for {
		select {
		case <-a.bgCtx.Done():
			return
		case includeDevices := <-a.refreshDrivesCh:
			m, d := a.fetchDrives()
			a.cacheMu.Lock()
			a.lastDriveMask = m
			a.drivesCache = d
			a.drivesLoaded = true
			a.cacheMu.Unlock()
			if a.ctx != nil {
				runtime.EventsEmit(a.ctx, "drives:updated", d)
			}
			if includeDevices {
				go a.refreshShellDevicesAsync()
			}
		case <-ticker.C:
			tickCount++
			curMask, err := windows.GetLogicalDrives()
			if err != nil {
				continue
			}
			a.cacheMu.RLock()
			prevMask := a.lastDriveMask
			a.cacheMu.RUnlock()

			// Instant hot-plug detection via bitmask (zero disk I/O when unchanged).
			if curMask != prevMask {
				m, d := a.fetchDrives()
				a.cacheMu.Lock()
				a.lastDriveMask = m
				a.drivesCache = d
				a.drivesLoaded = true
				a.cacheMu.Unlock()
				if a.ctx != nil {
					runtime.EventsEmit(a.ctx, "drives:updated", d)
				}
				go a.refreshShellDevicesAsync()
				continue
			}

			// Gentle free-space refresh every 30s (never spawns PowerShell).
			if tickCount%6 == 0 {
				m, d := a.fetchDrives()
				a.cacheMu.Lock()
				a.lastDriveMask = m
				a.drivesCache = d
				a.drivesLoaded = true
				a.cacheMu.Unlock()
				if a.ctx != nil {
					runtime.EventsEmit(a.ctx, "drives:updated", d)
				}
			}
		}
	}
}

func (a *App) refreshShellDevicesAsync() {
	if a.bgCtx != nil && a.bgCtx.Err() != nil {
		return
	}
	devs := a.fetchShellDevices(a.bgCtx)
	a.cacheMu.Lock()
	a.devicesCache = devs
	a.devicesLoaded = true
	a.cacheMu.Unlock()
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "devices:updated", devs)
	}
}

// RefreshDrives triggers a non-blocking background refresh of drives (and optionally MTP devices).
func (a *App) RefreshDrives(includeDevices bool) {
	select {
	case a.refreshDrivesCh <- includeDevices:
	default:
	}
}

// GetCachedQuickBloat returns the last background-computed quick bloat summary without rescanning.
func (a *App) GetCachedQuickBloat() *QuickBloatSummary {
	a.cacheMu.RLock()
	defer a.cacheMu.RUnlock()
	return a.bloatCache
}

// --- Window chrome controls (frameless Windows 11 title bar) ---

func (a *App) WindowMinimize() {
	if a.ctx != nil {
		runtime.WindowMinimise(a.ctx)
	}
}

func (a *App) WindowToggleMaximize() bool {
	if a.ctx == nil {
		return false
	}
	if a.maximized {
		runtime.WindowUnmaximise(a.ctx)
		a.maximized = false
	} else {
		runtime.WindowMaximise(a.ctx)
		a.maximized = true
	}
	return a.maximized
}

func (a *App) WindowClose() {
	if a.ctx != nil {
		runtime.Quit(a.ctx)
	}
}

// --- Environment & drives ---

func (a *App) GetAppInfo() AppInfo {
	up := os.Getenv("USERPROFILE")
	user := os.Getenv("USERNAME")
	if user == "" && up != "" {
		user = filepath.Base(up)
	}
	var quick []QuickFolder
	if up != "" {
		candidates := []QuickFolder{
			{Label: "Downloads", Path: filepath.Join(up, "Downloads"), Kind: "downloads"},
			{Label: "Documents", Path: filepath.Join(up, "Documents"), Kind: "documents"},
			{Label: "Desktop", Path: filepath.Join(up, "Desktop"), Kind: "desktop"},
			{Label: "Pictures", Path: filepath.Join(up, "Pictures"), Kind: "pictures"},
			{Label: "Videos", Path: filepath.Join(up, "Videos"), Kind: "videos"},
			{Label: "Music", Path: filepath.Join(up, "Music"), Kind: "music"},
		}
		for _, c := range candidates {
			if fi, err := os.Stat(c.Path); err == nil && fi.IsDir() {
				quick = append(quick, c)
			}
		}
	}
	return AppInfo{
		Elevated:     windows.GetCurrentProcessToken().IsElevated(),
		Username:     user,
		PreferDark:   windowsPrefersDark(),
		QuickFolders: quick,
	}
}

func windowsPrefersDark() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("AppsUseLightTheme")
	if err != nil {
		return true
	}
	return v == 0
}

// ListDrives returns the cached drive snapshot immediately so the UI never blocks on slow media.
func (a *App) ListDrives() []DriveInfo {
	a.cacheMu.RLock()
	cached := a.drivesCache
	ready := a.drivesLoaded
	a.cacheMu.RUnlock()
	if ready {
		return cached
	}
	mask, drives := a.fetchDrives()
	a.cacheMu.Lock()
	a.lastDriveMask = mask
	a.drivesCache = drives
	a.drivesLoaded = true
	a.cacheMu.Unlock()
	return drives
}

func (a *App) fetchDrives() (uint32, []DriveInfo) {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return 0, nil
	}
	var out []DriveInfo
	for i := 0; i < 26; i++ {
		if mask&(1<<i) == 0 {
			continue
		}
		letter := string(rune('A' + i))
		root := letter + `:\`
		rootPtr, err := windows.UTF16PtrFromString(root)
		if err != nil {
			continue
		}
		dt := windows.GetDriveType(rootPtr)
		if dt == windows.DRIVE_UNKNOWN || dt == windows.DRIVE_NO_ROOT_DIR {
			continue
		}
		typeName := "Local Disk"
		switch dt {
		case windows.DRIVE_REMOVABLE:
			typeName = "Removable Drive"
		case windows.DRIVE_REMOTE:
			typeName = "Network Drive"
		case windows.DRIVE_CDROM:
			typeName = "Optical Drive"
		case windows.DRIVE_RAMDISK:
			typeName = "RAM Disk"
		}

		// Skip blocking volume/space queries on drives currently saturated by a transfer.
		busy := a.isVolumeBusy(root)
		var volName [256]uint16
		var fsName [64]uint16
		label := typeName
		fs := ""
		var freeAvail, total, totalFree, used uint64
		var pct float64

		if busy {
			// Reuse previous cached metadata for the busy drive so USB transfers stay uninterrupted.
			a.cacheMu.RLock()
			for _, prev := range a.drivesCache {
				if strings.EqualFold(prev.Root, root) {
					label = prev.Label
					fs = prev.FileSystem
					typeName = prev.DriveType
					total = prev.TotalBytes
					freeAvail = prev.FreeBytes
					used = prev.UsedBytes
					pct = prev.UsedPct
					break
				}
			}
			a.cacheMu.RUnlock()
		} else {
			if err := windows.GetVolumeInformation(rootPtr, &volName[0], uint32(len(volName)), nil, nil, nil, &fsName[0], uint32(len(fsName))); err == nil {
				if n := strings.TrimSpace(syscall.UTF16ToString(volName[:])); n != "" {
					label = n
				}
				fs = strings.TrimSpace(syscall.UTF16ToString(fsName[:]))
			}
			spaceErr := windows.GetDiskFreeSpaceEx(rootPtr, &freeAvail, &total, &totalFree)
			if spaceErr == nil && total > 0 {
				used = total - freeAvail
				pct = float64(used) * 100 / float64(total)
			} else if dt == windows.DRIVE_REMOTE {
				typeName = "Disconnected Network Drive"
				if unc := remoteUNCForDrive(letter); unc != "" {
					label = unc
				}
			}
		}

		d := DriveInfo{
			Letter:     letter,
			Root:       root,
			Label:      label,
			FileSystem: fs,
			DriveType:  typeName,
			TotalBytes: total,
			FreeBytes:  freeAvail,
			UsedBytes:  used,
			UsedPct:    pct,
		}

		idxPath := index.PathForRoot(index.DefaultDir(), root)
		if meta, mErr := index.ReadMeta(idxPath); mErr == nil {
			d.Indexed = true
			d.IndexFiles = meta.Files
			d.IndexBuiltAt = meta.CreatedAt.Format(time.RFC3339)
		}
		if sIdx := a.getSmartIndex(root); sIdx != nil {
			d.SmartIndexed = true
			d.SmartIndexScope = sIdx.scope
			d.SmartIndexFiles = uint64(len(sIdx.entries))
		}
		out = append(out, d)
	}
	return mask, out
}

// --- Folder browsing & shell actions ---

func (a *App) isElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

// RelaunchAsAdmin prompts Windows UAC to restart CleanWin Explorer with Administrator privileges.
func (a *App) RelaunchAsAdmin() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := shellExecute("runas", exe, ""); err != nil {
		return err
	}
	if a.ctx != nil {
		runtime.Quit(a.ctx)
	}
	return nil
}

// CheckAdminRequired reports whether path requires Administrator elevation to enter.
func (a *App) CheckAdminRequired(path string) AdminCheckResult {
	if a.isElevated() {
		return AdminCheckResult{Required: false}
	}
	req, reason := cleaner.IsAdminOnlyPath(filepath.Clean(path))
	return AdminCheckResult{Required: req, Reason: reason}
}

func (a *App) ListDir(path string) ([]scanner.DirItem, error) {
	clean := filepath.Clean(path)
	if blocked, reason := cleaner.IsAdminOnlyPath(clean); blocked && !a.isElevated() {
		return nil, fmt.Errorf("ADMIN_REQUIRED: Administrator permission is required to open %s (%s)", reason, clean)
	}
	items, err := scanner.ListDirImmediate(clean)
	if err != nil {
		return nil, err
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].IsDir != items[j].IsDir {
			return items[i].IsDir
		}
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})
	return items, nil
}

func (a *App) OpenPath(path string) error {
	clean := filepath.Clean(path)
	if blocked, reason := cleaner.IsAdminOnlyPath(clean); blocked && !a.isElevated() {
		return fmt.Errorf("ADMIN_REQUIRED: Administrator permission is required to open %s (%s)", reason, clean)
	}
	return shellExecute("open", clean, "")
}

func (a *App) RevealInExplorer(path string) error {
	return shellExecute("open", "explorer.exe", fmt.Sprintf(`/select,"%s"`, path))
}

func shellExecute(verb, file, params string) error {
	vPtr, _ := windows.UTF16PtrFromString(verb)
	fPtr, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	var pPtr uintptr
	if params != "" {
		pp, _ := windows.UTF16PtrFromString(params)
		pPtr = uintptr(unsafe.Pointer(pp))
	}
	r, _, _ := procShellExecute.Call(0, uintptr(unsafe.Pointer(vPtr)), uintptr(unsafe.Pointer(fPtr)), pPtr, 0, 1)
	if r <= 32 {
		return fmt.Errorf("ShellExecuteW failed (code %d)", r)
	}
	return nil
}

func (a *App) CreateFolder(parent, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, `\/:*?"<>|`) {
		return "", fmt.Errorf("invalid folder name %q", name)
	}
	target := filepath.Join(filepath.Clean(parent), name)
	if blocked, reason := cleaner.IsAdminOnlyPath(target); blocked && !a.isElevated() {
		return "", fmt.Errorf("ADMIN_REQUIRED: Administrator permission is required to modify %s", reason)
	}
	if err := os.Mkdir(target, 0o755); err != nil {
		return "", err
	}
	return target, nil
}

func (a *App) RenameItem(oldPath, newName string) (string, error) {
	newName = strings.TrimSpace(newName)
	if newName == "" || strings.ContainsAny(newName, `\/:*?"<>|`) {
		return "", fmt.Errorf("invalid name %q", newName)
	}
	cleanOld := filepath.Clean(oldPath)
	if blocked, reason := cleaner.IsInteractiveProtectedPath(cleanOld); blocked {
		return "", fmt.Errorf("refusing to rename protected %s", reason)
	}
	newPath := filepath.Join(filepath.Dir(cleanOld), newName)
	invalidateThumbPrefix(cleanOld)
	if err := os.Rename(cleanOld, newPath); err != nil {
		return "", err
	}
	return newPath, nil
}

func (a *App) DeleteItems(paths []string, permanent bool) DeleteResult {
	res := DeleteResult{Errors: map[string]string{}}
	for _, raw := range paths {
		p := filepath.Clean(raw)
		if blocked, reason := cleaner.IsInteractiveProtectedPath(p); blocked {
			res.Errors[p] = "protected: " + reason
			continue
		}
		invalidateThumbPrefix(p)
		doDelete := func() error {
			if permanent {
				return os.RemoveAll(p)
			}
			return cleaner.MoveToRecycleBin(p)
		}
		err := doDelete()
		// Retry once briefly in case a shell thumbnail/preview handler was still releasing the handle.
		if err != nil {
			time.Sleep(150 * time.Millisecond)
			err = doDelete()
		}
		if err != nil {
			res.Errors[p] = err.Error()
		} else {
			res.Deleted = append(res.Deleted, p)
		}
	}
	if len(res.Errors) == 0 {
		res.Errors = nil
	}
	return res
}

// --- Persistent index & instant search ---

func (a *App) getOrLoadTree(root string, allowScan bool) (*scanner.Tree, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	key := strings.ToLower(filepath.Clean(absRoot))

	a.mu.Lock()
	if t, ok := a.trees[key]; ok {
		a.mu.Unlock()
		return t, nil
	}
	a.mu.Unlock()

	idxPath := index.PathForRoot(index.DefaultDir(), absRoot)
	if t, _, err := index.Load(idxPath); err == nil {
		a.mu.Lock()
		a.trees[key] = t
		a.mu.Unlock()
		return t, nil
	}

	if !allowScan {
		return nil, fmt.Errorf("no index built yet for %s", absRoot)
	}
	parent := a.bgCtx
	if parent == nil {
		parent = context.Background()
	}
	return a.scanAndSaveIndex(parent, absRoot)
}

func (a *App) scanAndSaveIndex(ctx context.Context, absRoot string) (*scanner.Tree, error) {
	key := strings.ToLower(filepath.Clean(absRoot))
	sc, err := scanner.New("auto", absRoot)
	if err != nil {
		return nil, err
	}
	tree, err := sc.Scan(ctx, absRoot, scanner.ScanOptions{}, func(st scanner.ScanStats) {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "index:progress", map[string]any{
				"root":    absRoot,
				"files":   st.Files,
				"dirs":    st.Dirs,
				"bytes":   st.TotalBytes,
				"elapsed": st.Elapsed.Milliseconds(),
				"scope":   "full",
			})
		}
	})
	if err != nil && sc.Name() == "ntfs-mft" && ctx.Err() == nil {
		sc = &scanner.WalkScanner{}
		tree, err = sc.Scan(ctx, absRoot, scanner.ScanOptions{}, func(st scanner.ScanStats) {
			if a.ctx != nil {
				runtime.EventsEmit(a.ctx, "index:progress", map[string]any{
					"root":    absRoot,
					"files":   st.Files,
					"dirs":    st.Dirs,
					"bytes":   st.TotalBytes,
					"elapsed": st.Elapsed.Milliseconds(),
					"scope":   "full",
				})
			}
		})
	}
	if err != nil {
		return nil, err
	}
	idxPath := index.PathForRoot(index.DefaultDir(), absRoot)
	_ = index.Save(idxPath, tree)

	a.mu.Lock()
	a.trees[key] = tree
	a.mu.Unlock()
	return tree, nil
}

func (a *App) BuildIndex(root string) (string, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	key := strings.ToLower(filepath.Clean(absRoot))
	a.mu.Lock()
	if a.indexing[key] {
		a.mu.Unlock()
		return "already_running", nil
	}
	a.indexing[key] = true
	a.mu.Unlock()

	go func() {
		parent := a.bgCtx
		if parent == nil {
			parent = context.Background()
		}
		ctx, cancel := context.WithCancel(parent)
		a.setIndexCancel(cancel)
		defer func() {
			cancel()
			a.clearIndexCancel()
			a.mu.Lock()
			delete(a.indexing, key)
			a.mu.Unlock()
		}()
		tree, err := a.scanAndSaveIndex(ctx, absRoot)
		if a.ctx == nil {
			return
		}
		if ctx.Err() == context.Canceled {
			runtime.EventsEmit(a.ctx, "index:done", map[string]any{
				"root":      absRoot,
				"scope":     "full",
				"cancelled": true,
			})
			return
		}
		if err != nil {
			runtime.EventsEmit(a.ctx, "index:done", map[string]any{
				"root":  absRoot,
				"scope": "full",
				"error": err.Error(),
			})
			return
		}
		runtime.EventsEmit(a.ctx, "index:done", map[string]any{
			"root":    absRoot,
			"scope":   "full",
			"files":   tree.Stats.Files,
			"dirs":    tree.Stats.Dirs,
			"bytes":   tree.Stats.TotalBytes,
			"backend": tree.Backend,
		})
	}()
	return "started", nil
}

func (a *App) SearchDrive(query, root, ext, kind, liveDir string, limit int) (DesktopSearchResult, error) {
	if limit <= 0 {
		limit = 200
	}
	start := time.Now()
	absRoot, err := filepath.Abs(root)
	if err != nil {
		absRoot = filepath.Clean(root)
	}
	if !strings.HasSuffix(absRoot, `\`) && len(absRoot) == 2 && absRoot[1] == ':' {
		absRoot += `\`
	}

	// If liveDir is a specific subfolder (e.g. D:\Photos or C:\Program Files),
	// strictly scope BOTH results and indexing to that folder only.
	scopeDir := ""
	if strings.TrimSpace(liveDir) != "" {
		cleanLive := filepath.Clean(liveDir)
		if !isDriveRootPath(cleanLive) && strings.EqualFold(filepath.VolumeName(cleanLive), filepath.VolumeName(absRoot)) {
			scopeDir = cleanLive
		}
	}

	seen := make(map[string]bool)
	merged := make([]fileops.SearchHit, 0)
	total := 0
	liveCount := 0

	addHit := func(h fileops.SearchHit, isLive bool) {
		if scopeDir != "" && !isUnderDir(h.Path, scopeDir) {
			return
		}
		k := strings.ToLower(h.Path)
		if seen[k] {
			return
		}
		seen[k] = true
		merged = append(merged, h)
		total++
		if isLive {
			liveCount++
		}
	}

	// 1. Instant live check in the currently open folder (~1 ms) so brand-new files show up immediately.
	if liveDir != "" && strings.EqualFold(filepath.VolumeName(liveDir), filepath.VolumeName(absRoot)) {
		for _, h := range searchLiveDir(liveDir, query, ext, kind) {
			addHit(h, true)
		}
	}

	// 2. Folder-only index when scoped to a subfolder (covers C:\Program Files, D:\Photos, etc. without scanning the whole drive).
	var fIdx *smartIndex
	if scopeDir != "" {
		fIdx = a.getFolderIndex(scopeDir)
		if fIdx != nil {
			fHits, _ := searchSmartEntries(fIdx, query, ext, kind, scopeDir)
			for _, h := range fHits {
				addHit(h, false)
			}
		}
	}

	// 3. Full drive index (if previously built on disk or loaded in RAM), filtered to scopeDir when set.
	hasFull := false
	if tree, tErr := a.getOrLoadTree(absRoot, false); tErr == nil {
		hasFull = true
		fullRes := fileops.Search(tree, fileops.SearchOptions{
			Query:      query,
			Extension:  ext,
			TypeFilter: kind,
			Limit:      limit,
			ScopeDir:   scopeDir,
		})
		for _, h := range fullRes.Hits {
			addHit(h, false)
		}
	}

	// 4. Lightweight startup smart index (personal folders on C:, data drives like D:), filtered to scopeDir when set.
	sIdx := a.getSmartIndex(absRoot)
	if sIdx != nil {
		sHits, _ := searchSmartEntries(sIdx, query, ext, kind, scopeDir)
		for _, h := range sHits {
			addHit(h, false)
		}
	}

	sort.Slice(merged, func(i, j int) bool {
		if merged[i].Size != merged[j].Size {
			return merged[i].Size > merged[j].Size
		}
		return strings.ToLower(merged[i].Path) < strings.ToLower(merged[j].Path)
	})
	if len(merged) > limit {
		merged = merged[:limit]
	}

	scope := "none"
	switch {
	case scopeDir != "" && fIdx != nil:
		scope = "folder"
	case scopeDir != "" && (hasFull || sIdx != nil):
		scope = "folder"
	case hasFull && sIdx != nil:
		scope = "full+" + sIdx.scope
	case hasFull:
		scope = "full"
	case sIdx != nil:
		scope = sIdx.scope
	case liveCount > 0:
		scope = "live"
	}

	canAuto := false
	if scopeDir != "" {
		// In a specific folder, auto-index ONLY that folder when it hasn't been folder-indexed yet (or on 0 matches & stale).
		if fIdx == nil || total == 0 {
			canAuto = a.canAutoRefreshFolder(scopeDir)
		}
	} else if total == 0 {
		canAuto, _ = a.canAutoRefreshSmart(absRoot)
	}

	return DesktopSearchResult{
		SearchResult: fileops.SearchResult{
			Root:         absRoot,
			Query:        query,
			TotalMatches: total,
			SearchMs:     float64(time.Since(start).Microseconds()) / 1000.0,
			Hits:         merged,
		},
		ScopeDir:       scopeDir,
		IndexScope:     scope,
		HasFullIndex:   hasFull,
		IsOSDrive:      isOSDriveRoot(absRoot),
		LiveMatches:    liveCount,
		CanAutoRefresh: canAuto,
	}, nil
}

// --- Multi-threaded file transfers ---

func (a *App) StartTransfer(req TransferReq) ([]string, error) {
	if len(req.Sources) == 0 || strings.TrimSpace(req.DestDir) == "" {
		return nil, fmt.Errorf("source and destination are required")
	}
	var ids []string
	destClean := filepath.Clean(req.DestDir)
	for _, rawSrc := range req.Sources {
		src := filepath.Clean(rawSrc)
		if _, err := os.Stat(src); err != nil {
			return nil, fmt.Errorf("source missing: %s", src)
		}
		dst := destClean
		if fi, err := os.Stat(src); err == nil && fi.IsDir() {
			if di, dErr := os.Stat(destClean); dErr == nil && di.IsDir() {
				base := filepath.Base(src)
				if !strings.EqualFold(filepath.Base(destClean), base) {
					dst = filepath.Join(destClean, base)
				}
			}
		}

		a.mu.Lock()
		a.transferSeq++
		id := fmt.Sprintf("tx-%d", a.transferSeq)
		ctx, cancel := context.WithCancel(context.Background())
		a.transferCanc[id] = cancel
		a.mu.Unlock()
		ids = append(ids, id)

		label := filepath.Base(src)
		a.markVolumeBusy(src, 1)
		a.markVolumeBusy(dst, 1)
		go func(txID, s, d, lbl string, c context.Context) {
			defer func() {
				a.markVolumeBusy(s, -1)
				a.markVolumeBusy(d, -1)
				a.mu.Lock()
				delete(a.transferCanc, txID)
				a.mu.Unlock()
				a.RefreshDrives(false)
			}()
			rep, err := fileops.Transfer(c, s, d, fileops.TransferOptions{
				Engine:       req.Engine,
				Move:         req.Move,
				Workers:      req.Workers,
				Conflict:     fileops.ConflictMode(req.Conflict),
				Verify:       req.Verify,
				PreserveTime: true,
				Progress: func(p fileops.TransferProgress) {
					if a.ctx == nil {
						return
					}
					runtime.EventsEmit(a.ctx, "transfer:progress", TransferEvent{
						ID:          txID,
						Label:       lbl,
						Src:         s,
						Dst:         d,
						Mode:        req.Engine,
						FilesDone:   p.FilesDone,
						TotalFiles:  p.TotalFiles,
						BytesDone:   p.BytesDone,
						TotalBytes:  p.TotalBytes,
						BytesPerSec: p.BytesPerSec,
						ETASec:      p.ETA.Seconds(),
					})
				},
			})
			ev := TransferEvent{
				ID:          txID,
				Label:       lbl,
				Src:         s,
				Dst:         d,
				Mode:        rep.Mode,
				FilesDone:   rep.FilesCopied,
				TotalFiles:  rep.FilesCopied + rep.FilesSkipped + rep.FilesFailed,
				BytesDone:   rep.BytesCopied,
				TotalBytes:  rep.BytesCopied,
				BytesPerSec: rep.AvgBytesPerS,
				ElapsedMs:   rep.ElapsedMs,
				Skipped:     rep.FilesSkipped,
				Failed:      rep.FilesFailed,
				Done:        true,
			}
			if err == context.Canceled {
				ev.Cancelled = true
			} else if err != nil {
				ev.Error = err.Error()
			}
			if a.ctx != nil {
				runtime.EventsEmit(a.ctx, "transfer:done", ev)
			}
		}(id, src, dst, label, ctx)
	}
	return ids, nil
}

func (a *App) CancelTransfer(id string) {
	a.mu.Lock()
	cancel := a.transferCanc[id]
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// --- Storage tools ---

func (a *App) ScanQuickBloat() (QuickBloatSummary, error) {
	start := time.Now()
	list, err := rules.LoadEmbedded()
	if err != nil {
		return QuickBloatSummary{}, err
	}
	findings, err := rules.Evaluate(a.ctx, list, rules.MatchOptions{Now: start})
	if err != nil {
		return QuickBloatSummary{}, err
	}
	var safeB, cacheB, revB uint64
	for _, f := range findings {
		switch f.Rule.Tier {
		case rules.TierSafe:
			safeB += f.ReclaimBytes
		case rules.TierCache:
			cacheB += f.ReclaimBytes
		case rules.TierReview:
			revB += f.ReclaimBytes
		}
	}
	return QuickBloatSummary{
		ElapsedMs:   time.Since(start).Milliseconds(),
		SafeBytes:   safeB,
		CacheBytes:  cacheB,
		ReviewBytes: revB,
		Findings:    findings,
	}, nil
}

func (a *App) ApplyClean(ruleIDs []string, recycle bool) (cleaner.Summary, error) {
	list, err := rules.LoadEmbedded()
	if err != nil {
		return cleaner.Summary{}, err
	}
	idFilter := map[string]bool{}
	for _, id := range ruleIDs {
		idFilter[id] = true
	}
	if len(idFilter) == 0 {
		return cleaner.Summary{}, fmt.Errorf("select at least one rule to clean")
	}
	findings, err := rules.Evaluate(a.ctx, list, rules.MatchOptions{
		Now:          time.Now(),
		RuleIDFilter: idFilter,
	})
	if err != nil {
		return cleaner.Summary{}, err
	}
	return cleaner.Execute(a.ctx, findings, cleaner.Options{
		Apply:   true,
		Recycle: recycle,
	})
}

func (a *App) GetApps(root string, includeMSIX bool) (apps.Report, error) {
	start := time.Now()
	installed, err := apps.ListInstalled(false)
	if err != nil {
		return apps.Report{}, err
	}
	if includeMSIX {
		installed = append(installed, apps.ListAppxPackages()...)
	}
	tree, err := a.getOrLoadTree(root, true)
	if err != nil {
		return apps.Report{}, err
	}
	rep := apps.Correlate(installed, tree, apps.DefaultEnvRoots(), "actual")
	rep.ElapsedMs = time.Since(start).Milliseconds()
	return rep, nil
}

func (a *App) GetCategories(root string) (fileops.CategoriesReport, error) {
	tree, err := a.getOrLoadTree(root, true)
	if err != nil {
		return fileops.CategoriesReport{}, err
	}
	return fileops.Categorize(tree), nil
}

func (a *App) GetProjects(root string, olderThanDays int) (fileops.ProjectsReport, error) {
	tree, err := a.getOrLoadTree(root, true)
	if err != nil {
		return fileops.ProjectsReport{}, err
	}
	return fileops.FindProjectBloat(tree, olderThanDays, time.Now()), nil
}

func (a *App) GetDupes(root string, minSizeMB int) (fileops.DupeReport, error) {
	if minSizeMB <= 0 {
		minSizeMB = 5
	}
	start := time.Now()
	tree, err := a.getOrLoadTree(root, true)
	if err != nil {
		return fileops.DupeReport{}, err
	}
	rep, err := fileops.FindDupes(a.ctx, tree, uint64(minSizeMB)*1024*1024, 50, 8)
	if err != nil {
		return fileops.DupeReport{}, err
	}
	rep.ElapsedMs = time.Since(start).Milliseconds()
	return rep, nil
}

func (a *App) GetTidy(root string) (fileops.TidyReport, error) {
	tree, err := a.getOrLoadTree(root, true)
	if err != nil {
		return fileops.TidyReport{}, err
	}
	return fileops.FindTidyItems(tree, 100), nil
}

func (a *App) PickFolder(title string) (string, error) {
	if a.ctx == nil {
		return "", nil
	}
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: title})
}
