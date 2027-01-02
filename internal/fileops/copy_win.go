//go:build windows

package fileops

import (
	"context"
	"fmt"
	"os"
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
	largeFileThreshold    = 4 * 1024 * 1024 // 4 MB
	progressContinue      = 0
	progressCancel        = 1
	findExInfoBasic       = 1
	findExSearchNameMatch = 0
	findFirstExLargeFetch = 2
)

var (
	k32Copy             = windows.NewLazySystemDLL("kernel32.dll")
	procCopyFileExW     = k32Copy.NewProc("CopyFileExW")
	procFindFirstFileEx = k32Copy.NewProc("FindFirstFileExW")

	progSeq   atomic.Uintptr
	progTable sync.Map // uintptr -> *copyProgState

	copyProgressCB = syscall.NewCallback(func(
		totalFileSize int64,
		totalBytesTransferred int64,
		streamSize int64,
		streamBytesTransferred int64,
		dwStreamNumber uintptr,
		dwCallbackReason uintptr,
		hSourceFile uintptr,
		hDestinationFile uintptr,
		lpData uintptr,
	) uintptr {
		v, ok := progTable.Load(lpData)
		if !ok {
			return progressContinue
		}
		st := v.(*copyProgState)
		if st.cancelFlag.Load() != 0 {
			return progressCancel
		}
		if totalBytesTransferred > st.lastBytes {
			delta := uint64(totalBytesTransferred - st.lastBytes)
			st.lastBytes = totalBytesTransferred
			st.bytesDone.Add(delta)
			st.emit(false)
		}
		return progressContinue
	})
)

type copyProgState struct {
	lastBytes  int64
	bytesDone  *atomic.Uint64
	cancelFlag *atomic.Int32
	emit       func(bool)
}

// ConflictMode controls what happens when a destination file already exists.
type ConflictMode string

const (
	ConflictSkip      ConflictMode = "skip"
	ConflictOverwrite ConflictMode = "overwrite"
	ConflictRename    ConflictMode = "rename"
)

// TransferOptions configures a parallel copy or move operation.
type TransferOptions struct {
	Engine       string // "win32" (default) or "robocopy"
	Move         bool
	Workers      int
	Conflict     ConflictMode
	Verify       bool
	PreserveTime bool
	Progress     func(TransferProgress)
}

// TransferProgress reports live transfer speed and completion metrics.
type TransferProgress struct {
	FilesDone   uint64        `json:"files_done"`
	TotalFiles  uint64        `json:"total_files"`
	BytesDone   uint64        `json:"bytes_done"`
	TotalBytes  uint64        `json:"total_bytes"`
	BytesPerSec float64       `json:"bytes_per_sec"`
	Elapsed     time.Duration `json:"elapsed"`
	ETA         time.Duration `json:"eta"`
}

// TransferReport summarizes the completed copy or move operation.
type TransferReport struct {
	Src           string   `json:"src"`
	Dst           string   `json:"dst"`
	Mode          string   `json:"mode"` // "copy", "move-instant", "move-cross-volume"
	Workers       int      `json:"workers"`
	Verified      bool     `json:"verified,omitempty"`
	FilesCopied   uint64   `json:"files_copied"`
	FilesSkipped  uint64   `json:"files_skipped"`
	FilesFailed   uint64   `json:"files_failed"`
	BytesCopied   uint64   `json:"bytes_copied"`
	ElapsedMs     int64    `json:"elapsed_ms"`
	AvgBytesPerS  float64  `json:"avg_bytes_per_sec"`
	FailedSamples []string `json:"failed_samples,omitempty"`
}

type copyTask struct {
	src  string
	dst  string
	size uint64
}

// Transfer performs an accelerated streaming hybrid Win32 copy or move:
//   - Same-volume moves use O(1) MoveFileExW metadata rename.
//   - Discovery uses FindFirstFileExW (FindExInfoBasic + LARGE_FETCH) and streams
//     files straight into parallel workers with zero per-file stat or Chtimes overhead.
//   - Small/medium files (< 4 MB) run across 8-16 parallel CopyFileExW workers.
//   - Large files (>= 4 MB) run across 4 dedicated CopyFileExW workers with live progress.
func Transfer(ctx context.Context, src, dst string, opts TransferOptions) (TransferReport, error) {
	start := time.Now()
	absSrc, err := filepath.Abs(src)
	if err != nil {
		return TransferReport{}, err
	}
	absDst, err := filepath.Abs(dst)
	if err != nil {
		return TransferReport{}, err
	}
	absSrc = filepath.Clean(absSrc)
	absDst = filepath.Clean(absDst)

	srcInfo, err := os.Lstat(absSrc)
	if err != nil {
		return TransferReport{}, err
	}
	if srcInfo.Mode()&os.ModeSymlink != 0 {
		return TransferReport{}, fmt.Errorf("refusing symlink/junction source %s", absSrc)
	}

	// Prevent copying a directory into itself (infinite recursion).
	if srcInfo.IsDir() {
		rel, rErr := filepath.Rel(strings.ToLower(absSrc), strings.ToLower(absDst))
		if rErr == nil && (rel == "." || (rel != ".." && !strings.HasPrefix(rel, `..\`))) {
			return TransferReport{}, fmt.Errorf("cannot copy/move directory %s into itself (%s)", absSrc, absDst)
		}
	}

	if opts.Conflict == "" {
		opts.Conflict = ConflictSkip
	}
	engine, err := NormalizeEngine(opts.Engine)
	if err != nil {
		return TransferReport{}, err
	}
	workers := opts.Workers
	largeWorkers := 4
	if workers <= 0 {
		workers, largeWorkers = detectOptimalWorkers(absSrc, absDst)
	} else if isRemovableOrFAT(absDst) || isRemovableOrFAT(absSrc) {
		// Even with an explicit worker hint, avoid thrashing removable/FAT32 media with concurrent large writes.
		largeWorkers = 1
		if workers > 2 && isFAT32(absDst) {
			workers = 1
		}
	}
	if workers < largeWorkers {
		largeWorkers = workers
	}

	// Check if destination already exists; if brand-new, skip per-file Lstat conflict checks.
	_, dstStatErr := os.Lstat(absDst)
	dstFresh := os.IsNotExist(dstStatErr)

	// Optional native robocopy /MT delegation (keeps instant MoveFileExW for same-volume moves).
	if engine == "robocopy" {
		sameVolMove := opts.Move && strings.EqualFold(filepath.VolumeName(absSrc), filepath.VolumeName(absDst)) && !opts.Verify && dstFresh
		if !sameVolMove {
			if rep, handled, rErr := transferRobocopy(ctx, absSrc, absDst, srcInfo, workers, opts, start); handled {
				return rep, rErr
			}
		}
	}

	mode := "copy"
	if opts.Move {
		sameVol := strings.EqualFold(filepath.VolumeName(absSrc), filepath.VolumeName(absDst))
		if sameVol && !opts.Verify && dstFresh {
			if err := os.MkdirAll(filepath.Dir(absDst), 0o755); err == nil {
				if mvErr := moveFileInstant(absSrc, absDst); mvErr == nil {
					var bytes, files uint64
					if !srcInfo.IsDir() {
						bytes = uint64(srcInfo.Size())
						files = 1
					}
					elapsed := time.Since(start)
					return TransferReport{
						Src:          absSrc,
						Dst:          absDst,
						Mode:         "move-instant",
						Workers:      1,
						FilesCopied:  files,
						BytesCopied:  bytes,
						ElapsedMs:    elapsed.Milliseconds(),
						AvgBytesPerS: bytesPerSec(bytes, elapsed),
					}, nil
				}
			}
		}
		mode = "move-cross-volume"
	}

	var (
		totalFiles   atomic.Uint64
		totalBytes   atomic.Uint64
		filesDone    atomic.Uint64
		filesCopied  atomic.Uint64
		filesSkipped atomic.Uint64
		filesFailed  atomic.Uint64
		bytesDone    atomic.Uint64
		bytesCopied  atomic.Uint64
		cancelFlag   atomic.Int32
		failMu       sync.Mutex
		failSamples  []string
		lastProg     atomic.Int64
	)
	lastProg.Store(start.UnixNano())

	doneCtx := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			cancelFlag.Store(1)
		case <-doneCtx:
		}
	}()
	defer close(doneCtx)

	emitProgress := func(force bool) {
		if opts.Progress == nil {
			return
		}
		now := time.Now().UnixNano()
		prev := lastProg.Load()
		if !force && now-prev < int64(100*time.Millisecond) {
			return
		}
		if force || lastProg.CompareAndSwap(prev, now) {
			elapsed := time.Since(start)
			doneB := bytesDone.Load()
			totB := totalBytes.Load()
			if totB > 0 && doneB > totB {
				doneB = totB
			}
			bps := bytesPerSec(doneB, elapsed)
			var eta time.Duration
			if bps > 0 && totB > doneB {
				eta = time.Duration(float64(totB-doneB)/bps) * time.Second
			}
			opts.Progress(TransferProgress{
				FilesDone:   filesDone.Load(),
				TotalFiles:  totalFiles.Load(),
				BytesDone:   doneB,
				TotalBytes:  totB,
				BytesPerSec: bps,
				Elapsed:     elapsed,
				ETA:         eta,
			})
		}
	}

	recordFail := func(msg string) {
		filesFailed.Add(1)
		failMu.Lock()
		if len(failSamples) < 10 {
			failSamples = append(failSamples, msg)
		}
		failMu.Unlock()
	}

	smallCh := make(chan copyTask, 4096)
	largeCh := make(chan copyTask, 256)

	var workerWG sync.WaitGroup
	startWorkers := func(ch <-chan copyTask, count int, useProgressCB bool) {
		for i := 0; i < count; i++ {
			workerWG.Add(1)
			go func() {
				defer workerWG.Done()
				for t := range ch {
					if ctx.Err() != nil {
						return
					}
					dstPath := t.dst
					if !dstFresh || opts.Conflict == ConflictRename {
						var skip bool
						dstPath, skip = resolveConflict(t.dst, opts.Conflict)
						if skip {
							filesSkipped.Add(1)
							filesDone.Add(1)
							bytesDone.Add(t.size)
							emitProgress(false)
							continue
						}
					}

					var reported uint64
					var cpErr error
					if useProgressCB {
						reported, cpErr = copyFileKernel(t.src, dstPath, &bytesDone, &cancelFlag, emitProgress)
					} else {
						cpErr = copyFileKernelSimple(t.src, dstPath, &cancelFlag)
						if cpErr == nil {
							bytesDone.Add(t.size)
						}
					}

					if cpErr != nil {
						if ctx.Err() == nil {
							recordFail(fmt.Sprintf("%s: %v", t.src, cpErr))
						}
					} else if opts.Verify {
						h1, e1 := hashFullFile(t.src)
						h2, e2 := hashFullFile(dstPath)
						if e1 != nil || e2 != nil || h1 != h2 {
							_ = os.Remove(dstPath)
							recordFail(fmt.Sprintf("%s: verify checksum mismatch", t.src))
						} else {
							filesCopied.Add(1)
							bytesCopied.Add(t.size)
							if opts.Move {
								_ = os.Remove(t.src)
							}
						}
					} else {
						if useProgressCB && reported < t.size {
							bytesDone.Add(t.size - reported)
						}
						filesCopied.Add(1)
						bytesCopied.Add(t.size)
						if opts.Move {
							_ = os.Remove(t.src)
						}
					}
					filesDone.Add(1)
					emitProgress(false)
				}
			}()
		}
	}

	// Start workers immediately so copying overlaps with directory enumeration!
	// Wait: when workers == 1 (USB/FAT32 sequential mode), keep total concurrent writers strictly at 1
	// by using a single unified queue so small and large files never fight for the same erase block.
	if workers == 1 && largeWorkers == 1 {
		unifiedCh := make(chan copyTask, 4096)
		startWorkers(unifiedCh, 1, true)
		smallCh = unifiedCh
		largeCh = unifiedCh
	} else {
		startWorkers(smallCh, workers, false)
		startWorkers(largeCh, largeWorkers, true)
	}
	closeChannels := func() {
		close(smallCh)
		if largeCh != smallCh {
			close(largeCh)
		}
	}

	// Producer: stream discovered files directly into smallCh / largeCh via FindFirstFileExW.
	if !srcInfo.IsDir() {
		target := absDst
		if di, err := os.Stat(absDst); err == nil && di.IsDir() {
			target = filepath.Join(absDst, filepath.Base(absSrc))
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			closeChannels()
			workerWG.Wait()
			return TransferReport{}, err
		}
		sz := uint64(srcInfo.Size())
		totalFiles.Add(1)
		totalBytes.Add(sz)
		t := copyTask{src: absSrc, dst: target, size: sz}
		if sz >= largeFileThreshold {
			largeCh <- t
		} else {
			smallCh <- t
		}
	} else {
		if err := os.MkdirAll(absDst, 0o755); err != nil {
			closeChannels()
			workerWG.Wait()
			return TransferReport{}, err
		}
		type dirPair struct {
			src string
			dst string
		}
		stack := []dirPair{{src: absSrc, dst: absDst}}
		for len(stack) > 0 {
			if ctx.Err() != nil {
				break
			}
			cur := stack[len(stack)-1]
			stack = stack[:len(stack)-1]

			entries, rErr := enumDirFast(cur.src)
			if rErr != nil {
				continue
			}
			for i := range entries {
				d := &entries[i]
				name := syscall.UTF16ToString(d.FileName[:])
				attrs := d.FileAttributes
				// Skip symlinks/junctions to prevent infinite traversal loops.
				if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
					continue
				}
				sp := filepath.Join(cur.src, name)
				dp := filepath.Join(cur.dst, name)
				if attrs&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
					_ = os.Mkdir(dp, 0o755)
					stack = append(stack, dirPair{src: sp, dst: dp})
					continue
				}
				sz := uint64(d.FileSizeHigh)<<32 | uint64(d.FileSizeLow)
				totalFiles.Add(1)
				totalBytes.Add(sz)
				t := copyTask{src: sp, dst: dp, size: sz}
				if sz >= largeFileThreshold {
					largeCh <- t
				} else {
					smallCh <- t
				}
			}
		}
	}

	closeChannels()
	workerWG.Wait()
	emitProgress(true)

	// Clean up emptied source directories on cross-volume move when no files failed.
	if opts.Move && srcInfo.IsDir() && filesFailed.Load() == 0 && filesSkipped.Load() == 0 {
		_ = removeEmptyTree(absSrc)
	}

	elapsed := time.Since(start)
	bc := bytesCopied.Load()
	return TransferReport{
		Src:           absSrc,
		Dst:           absDst,
		Mode:          mode,
		Workers:       workers,
		Verified:      opts.Verify,
		FilesCopied:   filesCopied.Load(),
		FilesSkipped:  filesSkipped.Load(),
		FilesFailed:   filesFailed.Load(),
		BytesCopied:   bc,
		ElapsedMs:     elapsed.Milliseconds(),
		AvgBytesPerS:  bytesPerSec(bc, elapsed),
		FailedSamples: failSamples,
	}, ctx.Err()
}

func enumDirFast(dir string) ([]windows.Win32finddata, error) {
	trimmed := strings.TrimRight(dir, `\`)
	if !strings.HasPrefix(trimmed, `\\?\`) && len(trimmed) >= 240 {
		trimmed = `\\?\` + trimmed
	}
	pattern, err := windows.UTF16PtrFromString(trimmed + `\*`)
	if err != nil {
		return nil, err
	}
	var data windows.Win32finddata
	r1, _, callErr := procFindFirstFileEx.Call(
		uintptr(unsafe.Pointer(pattern)),
		findExInfoBasic,
		uintptr(unsafe.Pointer(&data)),
		findExSearchNameMatch,
		0,
		findFirstExLargeFetch,
	)
	handle := windows.Handle(r1)
	if handle == windows.InvalidHandle {
		if callErr == windows.ERROR_FILE_NOT_FOUND || callErr == windows.ERROR_NO_MORE_FILES {
			return nil, nil
		}
		return nil, callErr
	}
	defer windows.FindClose(handle)

	out := make([]windows.Win32finddata, 0, 32)
	for {
		name := syscall.UTF16ToString(data.FileName[:])
		if name != "." && name != ".." {
			out = append(out, data)
		}
		if err := windows.FindNextFile(handle, &data); err != nil {
			if err == windows.ERROR_NO_MORE_FILES {
				break
			}
			return out, err
		}
	}
	return out, nil
}

func resolveConflict(dst string, mode ConflictMode) (string, bool) {
	if _, err := os.Lstat(dst); os.IsNotExist(err) {
		return dst, false
	}
	switch mode {
	case ConflictOverwrite:
		return dst, false
	case ConflictRename:
		ext := filepath.Ext(dst)
		base := strings.TrimSuffix(dst, ext)
		for i := 1; i < 10000; i++ {
			cand := fmt.Sprintf("%s (%d)%s", base, i, ext)
			if _, err := os.Lstat(cand); os.IsNotExist(err) {
				return cand, false
			}
		}
		return dst, true
	default: // ConflictSkip
		return dst, true
	}
}

func copyFileKernel(src, dst string, bytesDone *atomic.Uint64, cancelFlag *atomic.Int32, emit func(bool)) (uint64, error) {
	srcPtr, err := windows.UTF16PtrFromString(src)
	if err != nil {
		return 0, err
	}
	dstPtr, err := windows.UTF16PtrFromString(dst)
	if err != nil {
		return 0, err
	}

	id := progSeq.Add(1)
	st := &copyProgState{
		bytesDone:  bytesDone,
		cancelFlag: cancelFlag,
		emit:       emit,
	}
	progTable.Store(id, st)
	defer progTable.Delete(id)

	r1, _, callErr := procCopyFileExW.Call(
		uintptr(unsafe.Pointer(srcPtr)),
		uintptr(unsafe.Pointer(dstPtr)),
		copyProgressCB,
		id,
		0,
		0,
	)
	if r1 == 0 {
		_ = os.Remove(dst)
		return uint64(st.lastBytes), callErr
	}
	return uint64(st.lastBytes), nil
}

func copyFileKernelSimple(src, dst string, cancelFlag *atomic.Int32) error {
	if cancelFlag.Load() != 0 {
		return context.Canceled
	}
	srcPtr, err := windows.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	dstPtr, err := windows.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	r1, _, callErr := procCopyFileExW.Call(
		uintptr(unsafe.Pointer(srcPtr)),
		uintptr(unsafe.Pointer(dstPtr)),
		0, 0, 0, 0,
	)
	if r1 == 0 {
		return callErr
	}
	return nil
}

func moveFileInstant(src, dst string) error {
	srcPtr, err := windows.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	dstPtr, err := windows.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(srcPtr, dstPtr, 0)
}

func removeEmptyTree(root string) error {
	var dirs []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			dirs = append(dirs, p)
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i])
	}
	return nil
}

func bytesPerSec(b uint64, d time.Duration) float64 {
	if d <= 0 {
		return 0
	}
	return float64(b) / d.Seconds()
}

// detectOptimalWorkers selects safe, high-throughput concurrency based on volume type & filesystem:
//   - Removable USB / FAT32: 1 sequential writer (prevents controller erase-block & FAT lock thrashing)
//   - exFAT fixed/USB: 2 small / 1 large
//   - Network share (SMB): 4 small / 2 large
//   - Fixed NVMe/SSD NTFS: 8-16 small / 4 large
func detectOptimalWorkers(src, dst string) (small int, large int) {
	dstType, dstFS := volumeTypeAndFS(dst)
	srcType, srcFS := volumeTypeAndFS(src)
	if dstType == windows.DRIVE_REMOVABLE || srcType == windows.DRIVE_REMOVABLE {
		if strings.EqualFold(dstFS, "FAT32") || strings.EqualFold(dstFS, "FAT") ||
			strings.EqualFold(srcFS, "FAT32") || strings.EqualFold(srcFS, "FAT") {
			return 1, 1
		}
		return 2, 1
	}
	if strings.EqualFold(dstFS, "FAT32") || strings.EqualFold(dstFS, "FAT") {
		return 1, 1
	}
	if strings.EqualFold(dstFS, "EXFAT") {
		return 2, 1
	}
	if dstType == windows.DRIVE_REMOTE || srcType == windows.DRIVE_REMOTE {
		return 4, 2
	}
	w := runtime.GOMAXPROCS(0) * 2
	if w < 8 {
		w = 8
	}
	if w > 16 {
		w = 16
	}
	return w, 4
}

func isRemovableOrFAT(path string) bool {
	dt, fs := volumeTypeAndFS(path)
	return dt == windows.DRIVE_REMOVABLE || strings.EqualFold(fs, "FAT32") || strings.EqualFold(fs, "FAT")
}

func isFAT32(path string) bool {
	_, fs := volumeTypeAndFS(path)
	return strings.EqualFold(fs, "FAT32") || strings.EqualFold(fs, "FAT")
}

func volumeTypeAndFS(path string) (uint32, string) {
	vol := filepath.VolumeName(path)
	if vol == "" {
		return windows.DRIVE_UNKNOWN, ""
	}
	rootPtr, err := windows.UTF16PtrFromString(vol + `\`)
	if err != nil {
		return windows.DRIVE_UNKNOWN, ""
	}
	dt := windows.GetDriveType(rootPtr)
	var fsBuf [64]uint16
	if err := windows.GetVolumeInformation(rootPtr, nil, 0, nil, nil, nil, &fsBuf[0], uint32(len(fsBuf))); err != nil {
		return dt, ""
	}
	return dt, syscall.UTF16ToString(fsBuf[:])
}
