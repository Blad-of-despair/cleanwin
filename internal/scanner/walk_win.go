//go:build windows

package scanner

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	findExInfoBasic                 = 1
	findExSearchNameMatch           = 0
	findFirstExLargeFetch           = 2
	fileAttributeRecallOnDataAccess = 0x00400000
	fileAttributeRecallOnOpen       = 0x00040000
)

var (
	kernel32            = windows.NewLazySystemDLL("kernel32.dll")
	procFindFirstFileEx = kernel32.NewProc("FindFirstFileExW")
)

func findFirstFileExW(pattern *uint16, data *windows.Win32finddata) (windows.Handle, error) {
	r1, _, err := procFindFirstFileEx.Call(
		uintptr(unsafe.Pointer(pattern)),
		findExInfoBasic,
		uintptr(unsafe.Pointer(data)),
		findExSearchNameMatch,
		0,
		findFirstExLargeFetch,
	)
	handle := windows.Handle(r1)
	if handle == windows.InvalidHandle {
		return windows.InvalidHandle, err
	}
	return handle, nil
}

// WalkScanner is the non-elevated parallel Win32 scanner using FindFirstFileExW.
type WalkScanner struct{}

func (s *WalkScanner) Name() string {
	return "parallel-win32"
}

type workItem struct {
	nodeID uint32
	path   string
	depth  int
}

func defaultWorkers(n int) int {
	if n > 0 {
		return n
	}
	w := runtime.GOMAXPROCS(0) * 2
	if w < 4 {
		w = 4
	}
	if w > 32 {
		w = 32
	}
	return w
}

func isCloudPlaceholder(attrs uint32) bool {
	return attrs&(windows.FILE_ATTRIBUTE_OFFLINE|fileAttributeRecallOnDataAccess|fileAttributeRecallOnOpen) != 0
}

func isReparsePoint(attrs uint32) bool {
	return attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

func entrySize(d *windows.Win32finddata) uint64 {
	return uint64(d.FileSizeHigh)<<32 | uint64(d.FileSizeLow)
}

func makeSearchPattern(dir string) string {
	trimmed := strings.TrimRight(dir, `\`)
	if trimmed == "" {
		return `\*`
	}
	// Preserve extended-length prefix for very long Windows paths (>260 chars).
	if !strings.HasPrefix(trimmed, `\\?\`) && len(trimmed) >= 240 {
		if strings.HasPrefix(trimmed, `\\`) {
			trimmed = `\\?\UNC\` + strings.TrimPrefix(trimmed, `\\`)
		} else {
			trimmed = `\\?\` + trimmed
		}
	}
	return trimmed + `\*`
}

func findDirEntries(dir string) ([]windows.Win32finddata, error) {
	pattern, err := windows.UTF16PtrFromString(makeSearchPattern(dir))
	if err != nil {
		return nil, err
	}
	var data windows.Win32finddata
	handle, err := findFirstFileExW(pattern, &data)
	if err != nil {
		if err == windows.ERROR_FILE_NOT_FOUND || err == windows.ERROR_NO_MORE_FILES {
			return nil, nil
		}
		return nil, err
	}
	defer windows.FindClose(handle)

	out := make([]windows.Win32finddata, 0, 32)
	for {
		name := syscall.UTF16ToString(data.FileName[:])
		if name != "." && name != ".." {
			out = append(out, data)
		}
		err = windows.FindNextFile(handle, &data)
		if err != nil {
			if err == windows.ERROR_NO_MORE_FILES {
				break
			}
			return out, err
		}
	}
	return out, nil
}

// Scan traverses root concurrently using FindFirstFileExW and returns a flat Tree.
func (s *WalkScanner) Scan(ctx context.Context, root string, opts ScanOptions, onProgress func(ScanStats)) (*Tree, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	absRoot = filepath.Clean(absRoot)

	start := time.Now()
	workers := defaultWorkers(opts.Workers)
	progressEvery := opts.ProgressEvery
	if progressEvery <= 0 {
		progressEvery = 150 * time.Millisecond
	}

	tree := &Tree{
		Root:    absRoot,
		Backend: s.Name(),
		Nodes: []Node{{
			Parent: NoParent,
			Name:   absRoot,
			Flags:  FlagDir,
		}},
	}

	var (
		mu         sync.Mutex
		cond       = sync.NewCond(&mu)
		queue      = []workItem{{nodeID: 0, path: absRoot, depth: 0}}
		active     int
		stopped    bool
		files      atomic.Uint64
		dirs       atomic.Uint64
		totalBytes atomic.Uint64
		deniedDirs atomic.Uint64
		reparse    atomic.Uint64
		cloudFiles atomic.Uint64
		lastProg   atomic.Int64
	)
	lastProg.Store(start.UnixNano())

	maybeProgress := func(force bool) {
		if onProgress == nil {
			return
		}
		now := time.Now().UnixNano()
		prev := lastProg.Load()
		if !force && now-prev < progressEvery.Nanoseconds() {
			return
		}
		if force || lastProg.CompareAndSwap(prev, now) {
			onProgress(ScanStats{
				Files:      files.Load(),
				Dirs:       dirs.Load(),
				TotalBytes: totalBytes.Load(),
				DeniedDirs: deniedDirs.Load(),
				Reparse:    reparse.Load(),
				CloudFiles: cloudFiles.Load(),
				Elapsed:    time.Since(start),
			})
		}
	}

	// Cancel broadcast watcher.
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			mu.Lock()
			stopped = true
			cond.Broadcast()
			mu.Unlock()
		case <-done:
		}
	}()

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				for len(queue) == 0 && active > 0 && !stopped {
					cond.Wait()
				}
				if stopped || (len(queue) == 0 && active == 0) {
					cond.Broadcast()
					mu.Unlock()
					return
				}
				item := queue[0]
				queue = queue[1:]
				active++
				mu.Unlock()

				entries, readErr := findDirEntries(item.path)

				if readErr != nil {
					deniedDirs.Add(1)
					mu.Lock()
					tree.Nodes[item.nodeID].Flags |= FlagAccessDenied
					tree.DeniedPaths = append(tree.DeniedPaths, item.path)
					active--
					if len(queue) == 0 && active == 0 {
						cond.Broadcast()
					}
					mu.Unlock()
					continue
				}

				if len(entries) > 0 {
					localNodes := make([]Node, 0, len(entries))
					localSubDirs := make([]int, 0, 8) // offset in localNodes
					localNames := make([]string, 0, 8)
					var fDelta, dDelta, bDelta, rDelta, cDelta uint64

					for idx := range entries {
						d := &entries[idx]
						name := syscall.UTF16ToString(d.FileName[:])
						attrs := d.FileAttributes
						modTime := d.LastWriteTime.Nanoseconds()

						node := Node{
							Parent:  item.nodeID,
							Name:    name,
							ModTime: modTime,
						}
						if attrs&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
							node.Flags |= FlagDir
							dDelta++
							if isReparsePoint(attrs) {
								node.Flags |= FlagReparse
								rDelta++
							} else if opts.MaxDepth == 0 || item.depth+1 < opts.MaxDepth {
								localSubDirs = append(localSubDirs, len(localNodes))
								localNames = append(localNames, name)
							}
						} else {
							fDelta++
							if isCloudPlaceholder(attrs) {
								node.Flags |= FlagCloudPlaceholder
								cDelta++
								// Cloud-only dehydrated files should not inflate local reclaimable bytes.
								node.Size = 0
							} else {
								sz := entrySize(d)
								node.Size = sz
								bDelta += sz
							}
							if isReparsePoint(attrs) {
								node.Flags |= FlagReparse
								rDelta++
							}
						}
						localNodes = append(localNodes, node)
					}

					files.Add(fDelta)
					dirs.Add(dDelta)
					totalBytes.Add(bDelta)
					reparse.Add(rDelta)
					cloudFiles.Add(cDelta)

					mu.Lock()
					base := uint32(len(tree.Nodes))
					tree.Nodes = append(tree.Nodes, localNodes...)
					for k, off := range localSubDirs {
						queue = append(queue, workItem{
							nodeID: base + uint32(off),
							path:   filepath.Join(item.path, localNames[k]),
							depth:  item.depth + 1,
						})
					}
					active--
					if len(localSubDirs) > 0 || (len(queue) == 0 && active == 0) {
						cond.Broadcast()
					}
					mu.Unlock()
				} else {
					mu.Lock()
					active--
					if len(queue) == 0 && active == 0 {
						cond.Broadcast()
					}
					mu.Unlock()
				}

				maybeProgress(false)
			}
		}()
	}

	wg.Wait()
	close(done)

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	tree.Rollup()
	tree.Duration = time.Since(start)
	tree.Stats = ScanStats{
		Files:      files.Load(),
		Dirs:       dirs.Load(),
		TotalBytes: totalBytes.Load(),
		DeniedDirs: deniedDirs.Load(),
		Reparse:    reparse.Load(),
		CloudFiles: cloudFiles.Load(),
		Elapsed:    tree.Duration,
	}
	maybeProgress(true)
	return tree, nil
}

// MeasureDir computes recursive disk usage for a target directory without storing every file node.
// When cutoff is non-zero, files modified at or after cutoff are counted in SkippedFiles/SkippedBytes.
func MeasureDir(ctx context.Context, root string, cutoff time.Time) (DirSummary, error) {
	var summary DirSummary
	info, err := windows.GetFileAttributes(mustUTF16(root))
	if err != nil {
		return summary, err
	}
	if info&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		sz, mod, cloud, fErr := statFile(root)
		if fErr != nil {
			return summary, fErr
		}
		summary.FileCount = 1
		if cloud {
			summary.CloudFiles = 1
			return summary, nil
		}
		if !cutoff.IsZero() && !mod.Before(cutoff) {
			summary.SkippedFiles = 1
			summary.SkippedBytes = sz
		} else {
			summary.TotalBytes = sz
		}
		summary.NewestMod = mod
		summary.OldestMod = mod
		return summary, nil
	}

	// Never traverse a root directory that is itself a junction/symlink.
	if isReparsePoint(info) {
		return summary, nil
	}

	workers := defaultWorkers(0)
	if workers > 16 {
		workers = 16
	}

	var (
		mu         sync.Mutex
		cond       = sync.NewCond(&mu)
		queue      = []string{root}
		active     int
		stopped    bool
		totalBytes atomic.Uint64
		fileCount  atomic.Uint64
		dirCount   atomic.Uint64
		deniedDirs atomic.Uint64
		skipFiles  atomic.Uint64
		skipBytes  atomic.Uint64
		cloudFiles atomic.Uint64
		newestNano atomic.Int64
		oldestNano atomic.Int64
	)

	updateModRange := func(modNano int64) {
		if modNano == 0 {
			return
		}
		for {
			cur := newestNano.Load()
			if cur >= modNano || newestNano.CompareAndSwap(cur, modNano) {
				break
			}
		}
		for {
			cur := oldestNano.Load()
			if (cur != 0 && cur <= modNano) || oldestNano.CompareAndSwap(cur, modNano) {
				break
			}
		}
	}

	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			mu.Lock()
			stopped = true
			cond.Broadcast()
			mu.Unlock()
		case <-done:
		}
	}()

	cutoffNano := int64(0)
	if !cutoff.IsZero() {
		cutoffNano = cutoff.UnixNano()
	}

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				for len(queue) == 0 && active > 0 && !stopped {
					cond.Wait()
				}
				if stopped || (len(queue) == 0 && active == 0) {
					cond.Broadcast()
					mu.Unlock()
					return
				}
				dir := queue[0]
				queue = queue[1:]
				active++
				mu.Unlock()

				entries, readErr := findDirEntries(dir)
				if readErr != nil {
					deniedDirs.Add(1)
					mu.Lock()
					active--
					if len(queue) == 0 && active == 0 {
						cond.Broadcast()
					}
					mu.Unlock()
					continue
				}

				var subdirs []string
				var tb, fc, dc, sf, sb, cf uint64
				var localNew, localOld int64
				for i := range entries {
					d := &entries[i]
					name := syscall.UTF16ToString(d.FileName[:])
					attrs := d.FileAttributes
					modNano := d.LastWriteTime.Nanoseconds()
					if modNano > localNew {
						localNew = modNano
					}
					if localOld == 0 || modNano < localOld {
						localOld = modNano
					}
					if attrs&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
						dc++
						if !isReparsePoint(attrs) {
							subdirs = append(subdirs, filepath.Join(dir, name))
						}
						continue
					}
					fc++
					if isCloudPlaceholder(attrs) {
						cf++
						continue
					}
					sz := entrySize(d)
					if cutoffNano != 0 && modNano >= cutoffNano {
						sf++
						sb += sz
					} else {
						tb += sz
					}
				}

				totalBytes.Add(tb)
				fileCount.Add(fc)
				dirCount.Add(dc)
				skipFiles.Add(sf)
				skipBytes.Add(sb)
				cloudFiles.Add(cf)
				if localNew > 0 {
					updateModRange(localNew)
				}
				if localOld > 0 {
					updateModRange(localOld)
				}

				mu.Lock()
				if len(subdirs) > 0 {
					queue = append(queue, subdirs...)
				}
				active--
				if len(subdirs) > 0 || (len(queue) == 0 && active == 0) {
					cond.Broadcast()
				}
				mu.Unlock()
			}
		}()
	}

	wg.Wait()
	close(done)

	if err := ctx.Err(); err != nil {
		return summary, err
	}

	summary.TotalBytes = totalBytes.Load()
	summary.FileCount = fileCount.Load()
	summary.DirCount = dirCount.Load()
	summary.DeniedDirs = deniedDirs.Load()
	summary.SkippedFiles = skipFiles.Load()
	summary.SkippedBytes = skipBytes.Load()
	summary.CloudFiles = cloudFiles.Load()
	if n := newestNano.Load(); n > 0 {
		summary.NewestMod = time.Unix(0, n)
	}
	if o := oldestNano.Load(); o > 0 {
		summary.OldestMod = time.Unix(0, o)
	}
	return summary, nil
}

func statFile(path string) (size uint64, mod time.Time, cloud bool, err error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, time.Time{}, false, err
	}
	var fad windows.Win32FileAttributeData
	if err := windows.GetFileAttributesEx(p, windows.GetFileExInfoStandard, (*byte)(unsafe.Pointer(&fad))); err != nil {
		return 0, time.Time{}, false, err
	}
	if isCloudPlaceholder(fad.FileAttributes) {
		cloud = true
	} else {
		size = uint64(fad.FileSizeHigh)<<32 | uint64(fad.FileSizeLow)
	}
	mod = time.Unix(0, fad.LastWriteTime.Nanoseconds())
	return size, mod, cloud, nil
}

func mustUTF16(s string) *uint16 {
	p, _ := windows.UTF16PtrFromString(s)
	return p
}

// DirItem describes a single immediate child entry returned by ListDirImmediate.
type DirItem struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	IsDir     bool   `json:"is_dir"`
	Size      uint64 `json:"size_bytes"`
	ModTimeMs int64  `json:"mod_time_ms"`
	Ext       string `json:"ext"`
	Hidden    bool   `json:"hidden,omitempty"`
	Reparse   bool   `json:"reparse,omitempty"`
	Cloud     bool   `json:"cloud,omitempty"`
}

// ListDirImmediate enumerates one directory using FindFirstFileExW (no recursion, no per-file stat).
func ListDirImmediate(dir string) ([]DirItem, error) {
	cleanDir := filepath.Clean(dir)
	entries, err := findDirEntries(cleanDir)
	if err != nil {
		return nil, err
	}
	items := make([]DirItem, 0, len(entries))
	for i := range entries {
		d := &entries[i]
		name := syscall.UTF16ToString(d.FileName[:])
		attrs := d.FileAttributes
		isDir := attrs&windows.FILE_ATTRIBUTE_DIRECTORY != 0
		cloud := isCloudPlaceholder(attrs)
		var sz uint64
		if !isDir && !cloud {
			sz = entrySize(d)
		}
		ext := ""
		if !isDir {
			ext = strings.ToLower(filepath.Ext(name))
		}
		items = append(items, DirItem{
			Name:      name,
			Path:      filepath.Join(cleanDir, name),
			IsDir:     isDir,
			Size:      sz,
			ModTimeMs: d.LastWriteTime.Nanoseconds() / 1e6,
			Ext:       ext,
			Hidden:    attrs&windows.FILE_ATTRIBUTE_HIDDEN != 0,
			Reparse:   isReparsePoint(attrs),
			Cloud:     cloud,
		})
	}
	return items, nil
}
