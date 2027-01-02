//go:build windows

package main

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"

	"cleanwin/internal/cleaner"
	"cleanwin/internal/fileops"
	"cleanwin/internal/scanner"
)

const (
	smartAutoRefreshCooldown = 10 * time.Minute
	smartMaxEntriesPerDrive  = 250_000
)

var smartSkipDirNames = map[string]bool{
	"node_modules":              true,
	".git":                      true,
	"$recycle.bin":              true,
	"system volume information": true,
	"__pycache__":               true,
	".next":                     true,
	".turbo":                    true,
	".pnpm-store":               true,
	"windows":                   true,
	"winsxs":                    true,
	"programdata":               true,
	"recovery":                  true,
}

type smartEntry struct {
	path      string
	name      string
	lowerName string
	ext       string
	isDir     bool
	size      uint64
	modTimeNs int64
}

type smartIndex struct {
	root    string
	scope   string // "personal" (OS drive user folders) or "smart" (data drive skipping dev/cache noise)
	builtAt time.Time
	entries []smartEntry
}

func isOSDriveRoot(root string) bool {
	sys := strings.TrimSpace(os.Getenv("SystemDrive"))
	if sys == "" {
		sys = `C:`
	}
	return strings.EqualFold(filepath.VolumeName(filepath.Clean(root)), filepath.VolumeName(sys+`\`))
}

func isFixedDriveRoot(root string) bool {
	vol := filepath.VolumeName(filepath.Clean(root))
	if vol == "" {
		return false
	}
	ptr, err := windows.UTF16PtrFromString(vol + `\`)
	if err != nil {
		return false
	}
	return windows.GetDriveType(ptr) == windows.DRIVE_FIXED
}

func osPersonalFolders() []string {
	up := strings.TrimSpace(os.Getenv("USERPROFILE"))
	if up == "" {
		return nil
	}
	names := []string{"Desktop", "Documents", "Downloads", "Pictures", "Videos", "Music", "OneDrive"}
	out := make([]string, 0, len(names))
	for _, n := range names {
		p := filepath.Join(up, n)
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			out = append(out, p)
		}
	}
	return out
}

func (a *App) setIndexCancel(cancel context.CancelFunc) {
	a.indexCancelMu.Lock()
	if a.indexCancel != nil {
		a.indexCancel()
	}
	a.indexCancel = cancel
	a.indexCancelMu.Unlock()
}

func (a *App) clearIndexCancel() {
	a.indexCancelMu.Lock()
	a.indexCancel = nil
	a.indexCancelMu.Unlock()
}

// CancelIndexing cancels any running smart or full background index job.
func (a *App) CancelIndexing() {
	a.indexCancelMu.Lock()
	cancel := a.indexCancel
	a.indexCancel = nil
	a.indexCancelMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *App) startSmartStartupIndexing() {
	// Small yield so first UI paint completes before disk I/O begins.
	select {
	case <-time.After(150 * time.Millisecond):
	case <-a.bgCtx.Done():
		return
	}

	a.cacheMu.RLock()
	drives := append([]DriveInfo(nil), a.drivesCache...)
	a.cacheMu.RUnlock()

	// Build OS drive personal folders first (typically < 1s), then fixed data drives.
	sort.SliceStable(drives, func(i, j int) bool {
		return isOSDriveRoot(drives[i].Root) && !isOSDriveRoot(drives[j].Root)
	})

	for _, d := range drives {
		if a.bgCtx.Err() != nil {
			return
		}
		if !isFixedDriveRoot(d.Root) || a.isVolumeBusy(d.Root) {
			continue
		}
		a.buildSmartIndexSync(a.bgCtx, d.Root, true)
	}
}

// RefreshSmartIndex triggers a background smart index rebuild for a single fixed drive.
func (a *App) RefreshSmartIndex(root string) string {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "error"
	}
	if !isFixedDriveRoot(absRoot) || a.isVolumeBusy(absRoot) {
		return "skipped"
	}
	key := strings.ToLower(filepath.Clean(absRoot))
	a.mu.Lock()
	if a.indexing[key] {
		a.mu.Unlock()
		return "already_running"
	}
	a.mu.Unlock()

	go a.buildSmartIndexSync(a.bgCtx, absRoot, false)
	return "started"
}

func (a *App) buildSmartIndexSync(parent context.Context, absRoot string, quietOnCancel bool) {
	if parent == nil {
		parent = context.Background()
	}
	cleanRoot := filepath.Clean(absRoot)
	if !strings.HasSuffix(cleanRoot, `\`) && len(cleanRoot) == 2 && cleanRoot[1] == ':' {
		cleanRoot += `\`
	}
	key := strings.ToLower(cleanRoot)

	a.mu.Lock()
	if a.indexing[key] {
		a.mu.Unlock()
		return
	}
	a.indexing[key] = true
	a.smartLastAttempt[key] = time.Now()
	a.mu.Unlock()

	ctx, cancel := context.WithCancel(parent)
	a.setIndexCancel(cancel)
	defer func() {
		cancel()
		a.clearIndexCancel()
		a.mu.Lock()
		delete(a.indexing, key)
		a.mu.Unlock()
	}()

	isOS := isOSDriveRoot(cleanRoot)
	scope := "smart"
	var seedDirs []string
	if isOS {
		scope = "personal"
		seedDirs = osPersonalFolders()
		if len(seedDirs) == 0 {
			return
		}
	} else {
		seedDirs = []string{cleanRoot}
	}

	entries := make([]smartEntry, 0, 2048)
	queue := append([]string(nil), seedDirs...)
	lastEmit := time.Now()
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "index:progress", map[string]any{
			"root":  cleanRoot,
			"files": 0,
			"scope": scope,
		})
	}

	// Record seed folders themselves so searching "Downloads" or "Pictures" matches.
	if isOS {
		for _, sd := range seedDirs {
			if fi, err := os.Stat(sd); err == nil {
				name := filepath.Base(sd)
				entries = append(entries, smartEntry{
					path:      sd,
					name:      name,
					lowerName: strings.ToLower(name),
					isDir:     true,
					modTimeNs: fi.ModTime().UnixNano(),
				})
			}
		}
	}

	for len(queue) > 0 {
		if ctx.Err() != nil || a.isVolumeBusy(cleanRoot) {
			if a.ctx != nil && (!quietOnCancel || ctx.Err() == context.Canceled) {
				runtime.EventsEmit(a.ctx, "index:done", map[string]any{
					"root":      cleanRoot,
					"scope":     scope,
					"cancelled": true,
				})
			}
			return
		}
		if len(entries) >= smartMaxEntriesPerDrive {
			break
		}

		cur := queue[0]
		queue = queue[1:]

		items, err := scanner.ListDirImmediate(cur)
		if err != nil {
			continue
		}
		for _, it := range items {
			lowerName := strings.ToLower(it.Name)
			entries = append(entries, smartEntry{
				path:      it.Path,
				name:      it.Name,
				lowerName: lowerName,
				ext:       it.Ext,
				isDir:     it.IsDir,
				size:      it.Size,
				modTimeNs: it.ModTimeMs * 1e6,
			})
			if len(entries) >= smartMaxEntriesPerDrive {
				break
			}
			if it.IsDir && !it.Reparse && !it.Cloud {
				if smartSkipDirNames[lowerName] {
					continue
				}
				queue = append(queue, it.Path)
			}
		}

		if a.ctx != nil && time.Since(lastEmit) >= 180*time.Millisecond {
			lastEmit = time.Now()
			runtime.EventsEmit(a.ctx, "index:progress", map[string]any{
				"root":  cleanRoot,
				"files": len(entries),
				"scope": scope,
			})
		}
	}

	idx := &smartIndex{
		root:    cleanRoot,
		scope:   scope,
		builtAt: time.Now(),
		entries: entries,
	}
	a.smartMu.Lock()
	a.smartIndexes[key] = idx
	a.smartMu.Unlock()

	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "index:done", map[string]any{
			"root":  cleanRoot,
			"files": len(entries),
			"scope": scope,
		})
	}
	a.RefreshDrives(false)
}

func isUnderDir(candidate, dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return true
	}
	c := strings.ToLower(filepath.Clean(candidate))
	d := strings.ToLower(filepath.Clean(dir))
	if c == d {
		return true
	}
	if !strings.HasSuffix(d, `\`) {
		d += `\`
	}
	return strings.HasPrefix(c, d)
}

func isDriveRootPath(p string) bool {
	clean := filepath.Clean(p)
	return len(clean) <= 3 && strings.HasSuffix(clean, `\`)
}

func folderIndexKey(dir string) string {
	clean := strings.ToLower(filepath.Clean(dir))
	if len(clean) > 3 && strings.HasSuffix(clean, `\`) {
		clean = strings.TrimRight(clean, `\`)
	}
	return "dir:" + clean
}

// RefreshFolderIndex indexes ONLY targetDir and its subfolders (never the whole drive).
func (a *App) RefreshFolderIndex(dir string) string {
	cleanDir := filepath.Clean(dir)
	if isDriveRootPath(cleanDir) {
		return a.RefreshSmartIndex(cleanDir)
	}
	if blocked, _ := cleaner.IsAdminOnlyPath(cleanDir); blocked && !a.isElevated() {
		return "admin_required"
	}
	if !isFixedDriveRoot(cleanDir) && !isRemovableOKForExplicit(cleanDir) {
		return "skipped"
	}
	if a.isVolumeBusy(cleanDir) {
		return "skipped"
	}
	key := folderIndexKey(cleanDir)
	a.mu.Lock()
	if a.indexing[key] {
		a.mu.Unlock()
		return "already_running"
	}
	a.mu.Unlock()

	go a.buildFolderIndexSync(a.bgCtx, cleanDir)
	return "started"
}

func isRemovableOKForExplicit(path string) bool {
	vol := filepath.VolumeName(filepath.Clean(path))
	if vol == "" {
		return false
	}
	ptr, err := windows.UTF16PtrFromString(vol + `\`)
	if err != nil {
		return false
	}
	dt := windows.GetDriveType(ptr)
	return dt == windows.DRIVE_FIXED || dt == windows.DRIVE_REMOVABLE
}

func (a *App) buildFolderIndexSync(parent context.Context, targetDir string) {
	if parent == nil {
		parent = context.Background()
	}
	cleanDir := filepath.Clean(targetDir)
	key := folderIndexKey(cleanDir)

	a.mu.Lock()
	if a.indexing[key] {
		a.mu.Unlock()
		return
	}
	a.indexing[key] = true
	a.smartLastAttempt[key] = time.Now()
	a.mu.Unlock()

	ctx, cancel := context.WithCancel(parent)
	a.setIndexCancel(cancel)
	defer func() {
		cancel()
		a.clearIndexCancel()
		a.mu.Lock()
		delete(a.indexing, key)
		a.mu.Unlock()
	}()

	entries := make([]smartEntry, 0, 512)
	queue := []string{cleanDir}
	lastEmit := time.Now()
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "index:progress", map[string]any{
			"root":  cleanDir,
			"files": 0,
			"scope": "folder",
		})
	}

	for len(queue) > 0 {
		if ctx.Err() != nil || a.isVolumeBusy(cleanDir) {
			if a.ctx != nil {
				runtime.EventsEmit(a.ctx, "index:done", map[string]any{
					"root":      cleanDir,
					"scope":     "folder",
					"cancelled": true,
				})
			}
			return
		}
		if len(entries) >= smartMaxEntriesPerDrive {
			break
		}
		cur := queue[0]
		queue = queue[1:]

		items, err := scanner.ListDirImmediate(cur)
		if err != nil {
			continue
		}
		for _, it := range items {
			lowerName := strings.ToLower(it.Name)
			entries = append(entries, smartEntry{
				path:      it.Path,
				name:      it.Name,
				lowerName: lowerName,
				ext:       it.Ext,
				isDir:     it.IsDir,
				size:      it.Size,
				modTimeNs: it.ModTimeMs * 1e6,
			})
			if len(entries) >= smartMaxEntriesPerDrive {
				break
			}
			if it.IsDir && !it.Reparse && !it.Cloud {
				if lowerName == "$recycle.bin" || lowerName == "system volume information" {
					continue
				}
				queue = append(queue, it.Path)
			}
		}

		if a.ctx != nil && time.Since(lastEmit) >= 150*time.Millisecond {
			lastEmit = time.Now()
			runtime.EventsEmit(a.ctx, "index:progress", map[string]any{
				"root":  cleanDir,
				"files": len(entries),
				"scope": "folder",
			})
		}
	}

	idx := &smartIndex{
		root:    cleanDir,
		scope:   "folder",
		builtAt: time.Now(),
		entries: entries,
	}
	a.smartMu.Lock()
	a.smartIndexes[key] = idx
	a.smartMu.Unlock()

	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "index:done", map[string]any{
			"root":  cleanDir,
			"files": len(entries),
			"scope": "folder",
		})
	}
}

func (a *App) getFolderIndex(dir string) *smartIndex {
	a.smartMu.RLock()
	defer a.smartMu.RUnlock()
	return a.smartIndexes[folderIndexKey(dir)]
}

func (a *App) canAutoRefreshFolder(dir string) bool {
	if a.isVolumeBusy(dir) || !isFixedDriveRoot(dir) {
		return false
	}
	key := folderIndexKey(dir)
	a.mu.Lock()
	running := a.indexing[key]
	lastTry := a.smartLastAttempt[key]
	a.mu.Unlock()
	if running {
		return false
	}
	if !lastTry.IsZero() && time.Since(lastTry) < 2*time.Minute {
		return false
	}
	idx := a.getFolderIndex(dir)
	return idx == nil || time.Since(idx.builtAt) >= 2*time.Minute
}

func (a *App) getSmartIndex(root string) *smartIndex {
	key := strings.ToLower(filepath.Clean(root))
	if !strings.HasSuffix(key, `\`) && len(key) == 2 && key[1] == ':' {
		key += `\`
	}
	a.smartMu.RLock()
	defer a.smartMu.RUnlock()
	return a.smartIndexes[key]
}

func (a *App) canAutoRefreshSmart(root string) (bool, string) {
	if !isFixedDriveRoot(root) {
		return false, "removable-or-network"
	}
	if a.isVolumeBusy(root) {
		return false, "drive-busy"
	}
	key := strings.ToLower(filepath.Clean(root))
	if !strings.HasSuffix(key, `\`) && len(key) == 2 && key[1] == ':' {
		key += `\`
	}
	a.mu.Lock()
	running := a.indexing[key]
	lastTry := a.smartLastAttempt[key]
	a.mu.Unlock()
	if running {
		return false, "already-indexing"
	}
	if !lastTry.IsZero() && time.Since(lastTry) < smartAutoRefreshCooldown {
		return false, "cooldown"
	}
	idx := a.getSmartIndex(root)
	if idx == nil || time.Since(idx.builtAt) >= smartAutoRefreshCooldown {
		return true, ""
	}
	return false, "fresh"
}

func searchSmartEntries(idx *smartIndex, query, ext, kind, scopeDir string) (hits []fileops.SearchHit, total int) {
	if idx == nil {
		return nil, 0
	}
	terms := strings.Fields(strings.ToLower(strings.TrimSpace(query)))
	extFilter := strings.ToLower(strings.TrimSpace(ext))
	if extFilter != "" && !strings.HasPrefix(extFilter, ".") {
		extFilter = "." + extFilter
	}
	typeFilter := strings.ToLower(strings.TrimSpace(kind))

	for i := range idx.entries {
		e := &idx.entries[i]
		if scopeDir != "" && !isUnderDir(e.path, scopeDir) {
			continue
		}
		if typeFilter == "file" && e.isDir {
			continue
		}
		if typeFilter == "dir" && !e.isDir {
			continue
		}
		if extFilter != "" && (e.isDir || e.ext != extFilter) {
			continue
		}
		if len(terms) > 0 {
			ok := true
			for _, t := range terms {
				if !strings.Contains(e.lowerName, t) {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
		}
		total++
		hits = append(hits, fileops.SearchHit{
			Path:      e.path,
			Name:      e.name,
			IsDir:     e.isDir,
			Size:      e.size,
			ModTimeNs: e.modTimeNs,
		})
	}
	return hits, total
}

// searchLiveDir performs an instant (~1 ms) live check of the currently open folder
// so brand-new files saved during the session appear immediately before re-indexing finishes.
func searchLiveDir(liveDir, query, ext, kind string) []fileops.SearchHit {
	clean := strings.TrimSpace(liveDir)
	if clean == "" {
		return nil
	}
	items, err := scanner.ListDirImmediate(filepath.Clean(clean))
	if err != nil {
		return nil
	}
	terms := strings.Fields(strings.ToLower(strings.TrimSpace(query)))
	extFilter := strings.ToLower(strings.TrimSpace(ext))
	if extFilter != "" && !strings.HasPrefix(extFilter, ".") {
		extFilter = "." + extFilter
	}
	typeFilter := strings.ToLower(strings.TrimSpace(kind))

	var out []fileops.SearchHit
	for _, it := range items {
		if typeFilter == "file" && it.IsDir {
			continue
		}
		if typeFilter == "dir" && !it.IsDir {
			continue
		}
		if extFilter != "" && (it.IsDir || it.Ext != extFilter) {
			continue
		}
		ln := strings.ToLower(it.Name)
		matched := true
		for _, t := range terms {
			if !strings.Contains(ln, t) {
				matched = false
				break
			}
		}
		if matched {
			out = append(out, fileops.SearchHit{
				Path:      it.Path,
				Name:      it.Name,
				IsDir:     it.IsDir,
				Size:      it.Size,
				ModTimeNs: it.ModTimeMs * 1e6,
			})
		}
	}
	return out
}
