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
	largeFileThreshold = 4 * 1024 * 1024 // 4 MB
	progressContinue   = 0
	progressCancel     = 1
)

var (
	k32Copy         = windows.NewLazySystemDLL("kernel32.dll")
	procCopyFileExW = k32Copy.NewProc("CopyFileExW")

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
	src     string
	dst     string
	size    uint64
	modTime time.Time
}

// Transfer performs an accelerated hybrid Win32 copy or move:
//   - Same-volume moves use O(1) MoveFileExW metadata rename.
//   - Small/medium files (< 4 MB) run across a parallel worker pool (8-16 workers).
//   - Large files (>= 4 MB) run through native kernel CopyFileExW with live progress & instant cancel.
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
	workers := opts.Workers
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0) * 2
		if workers < 8 {
			workers = 8
		}
		if workers > 16 {
			workers = 16
		}
	}

	mode := "copy"
	if opts.Move {
		sameVol := strings.EqualFold(filepath.VolumeName(absSrc), filepath.VolumeName(absDst))
		if sameVol && !opts.Verify {
			if _, statErr := os.Lstat(absDst); os.IsNotExist(statErr) {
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
		}
		mode = "move-cross-volume"
	}

	// Gather copy tasks and create destination directory skeleton upfront.
	var smallTasks, largeTasks []copyTask
	var totalBytes, totalFiles uint64

	if !srcInfo.IsDir() {
		target := absDst
		if di, err := os.Stat(absDst); err == nil && di.IsDir() {
			target = filepath.Join(absDst, filepath.Base(absSrc))
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return TransferReport{}, err
		}
		t := copyTask{src: absSrc, dst: target, size: uint64(srcInfo.Size()), modTime: srcInfo.ModTime()}
		totalBytes = t.size
		totalFiles = 1
		if t.size >= largeFileThreshold {
			largeTasks = append(largeTasks, t)
		} else {
			smallTasks = append(smallTasks, t)
		}
	} else {
		if err := os.MkdirAll(absDst, 0o755); err != nil {
			return TransferReport{}, err
		}
		walkErr := filepath.WalkDir(absSrc, func(p string, d os.DirEntry, wErr error) error {
			if wErr != nil {
				return nil
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if d.Type()&os.ModeSymlink != 0 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			rel, err := filepath.Rel(absSrc, p)
			if err != nil {
				return nil
			}
			target := filepath.Join(absDst, rel)
			if d.IsDir() {
				return os.MkdirAll(target, 0o755)
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			sz := uint64(info.Size())
			t := copyTask{src: p, dst: target, size: sz, modTime: info.ModTime()}
			totalBytes += sz
			totalFiles++
			if sz >= largeFileThreshold {
				largeTasks = append(largeTasks, t)
			} else {
				smallTasks = append(smallTasks, t)
			}
			return nil
		})
		if walkErr != nil {
			return TransferReport{}, walkErr
		}
	}

	var (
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
			if doneB > totalBytes {
				doneB = totalBytes
			}
			bps := bytesPerSec(doneB, elapsed)
			var eta time.Duration
			if bps > 0 && totalBytes > doneB {
				eta = time.Duration(float64(totalBytes-doneB)/bps) * time.Second
			}
			opts.Progress(TransferProgress{
				FilesDone:   filesDone.Load(),
				TotalFiles:  totalFiles,
				BytesDone:   doneB,
				TotalBytes:  totalBytes,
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

	runPool := func(tasks []copyTask, poolSize int, useProgressCB bool) {
		if len(tasks) == 0 {
			return
		}
		if poolSize > len(tasks) {
			poolSize = len(tasks)
		}
		ch := make(chan copyTask, len(tasks))
		for _, t := range tasks {
			ch <- t
		}
		close(ch)

		var wg sync.WaitGroup
		for i := 0; i < poolSize; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for t := range ch {
					if ctx.Err() != nil {
						return
					}
					dstPath, skip := resolveConflict(t.dst, opts.Conflict)
					if skip {
						filesSkipped.Add(1)
						filesDone.Add(1)
						bytesDone.Add(t.size)
						emitProgress(false)
						continue
					}

					var reported uint64
					var err error
					if useProgressCB {
						reported, err = copyFileKernel(t.src, dstPath, &bytesDone, &cancelFlag, emitProgress)
					} else {
						err = copyFileKernelSimple(t.src, dstPath, &cancelFlag)
						if err == nil {
							bytesDone.Add(t.size)
						}
					}

					if err != nil {
						if ctx.Err() == nil {
							recordFail(fmt.Sprintf("%s: %v", t.src, err))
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
					if opts.PreserveTime && err == nil && !t.modTime.IsZero() {
						// CopyFileExW preserves timestamps natively; touch only if caller changed target.
						_ = os.Chtimes(dstPath, t.modTime, t.modTime)
					}
					filesDone.Add(1)
					emitProgress(false)
				}
			}()
		}
		wg.Wait()
	}

	// Small/medium pool and dedicated large-file CopyFileExW pool run concurrently.
	var topWG sync.WaitGroup
	if len(smallTasks) > 0 {
		topWG.Add(1)
		go func() {
			defer topWG.Done()
			runPool(smallTasks, workers, false)
		}()
	}
	if len(largeTasks) > 0 {
		topWG.Add(1)
		go func() {
			defer topWG.Done()
			largeWorkers := 2
			if workers < largeWorkers {
				largeWorkers = workers
			}
			runPool(largeTasks, largeWorkers, true)
		}()
	}
	topWG.Wait()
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
