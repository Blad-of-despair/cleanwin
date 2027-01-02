//go:build windows

package fileops

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// isRobocopySuccess maps Windows robocopy exit codes (0-7 = success, 8+ = failure).
func isRobocopySuccess(code int) bool {
	return code >= 0 && code < 8
}

// transferRobocopy delegates bulk directory copy/move to Windows' built-in robocopy.exe /MT.
// Falls back to the Win32 engine automatically for single files, --verify, or --conflict rename.
func transferRobocopy(ctx context.Context, absSrc, absDst string, srcInfo os.FileInfo, workers int, opts TransferOptions, start time.Time) (TransferReport, bool, error) {
	if !srcInfo.IsDir() || opts.Verify || opts.Conflict == ConflictRename {
		return TransferReport{}, false, nil
	}
	roboPath, err := exec.LookPath("robocopy.exe")
	if err != nil {
		return TransferReport{}, false, nil
	}

	// Build robocopy arguments tuned for peak speed (minimal stdout pipe overhead).
	// On USB/FAT32 (workers <= 1), run strictly sequentially without /MT to avoid flash-controller thrashing.
	args := []string{
		absSrc,
		absDst,
		"/E",
	}
	if workers > 1 {
		args = append(args, fmt.Sprintf("/MT:%d", workers))
	}
	args = append(args,
		"/R:1",
		"/W:1",
		"/NFL",
		"/NDL",
		"/NJH",
		"/NJS",
		"/NP",
	)
	if opts.Move {
		args = append(args, "/MOVE")
	}
	switch opts.Conflict {
	case ConflictSkip:
		// Exclude changed/newer/older existing files so existing destination files are never overwritten.
		args = append(args, "/XC", "/XN", "/XO")
	case ConflictOverwrite:
		args = append(args, "/IS", "/IT")
	}

	cmd := exec.CommandContext(ctx, roboPath, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}

	runErr := cmd.Run()
	elapsed := time.Since(start)

	if ctx.Err() != nil {
		return TransferReport{
			Src:       absSrc,
			Dst:       absDst,
			Mode:      "robocopy",
			Workers:   workers,
			ElapsedMs: elapsed.Milliseconds(),
		}, true, ctx.Err()
	}

	exitCode := 0
	if runErr != nil {
		if ee, ok := runErr.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			return TransferReport{}, true, fmt.Errorf("robocopy launch failed: %w", runErr)
		}
	}
	if !isRobocopySuccess(exitCode) {
		return TransferReport{}, true, fmt.Errorf("robocopy exited with error code %d (see destination permissions or locked files)", exitCode)
	}

	// Measure copied totals quickly with FindFirstFileExW when reporting stats.
	targetStatsDir := absDst
	if opts.Move && exitCode == 0 {
		targetStatsDir = absDst
	}
	files, bytes := measureFast(targetStatsDir)

	mode := "robocopy-copy"
	if opts.Move {
		mode = "robocopy-move"
	}
	return TransferReport{
		Src:          absSrc,
		Dst:          absDst,
		Mode:         mode,
		Workers:      workers,
		FilesCopied:  files,
		BytesCopied:  bytes,
		ElapsedMs:    elapsed.Milliseconds(),
		AvgBytesPerS: bytesPerSec(bytes, elapsed),
	}, true, nil
}

func measureFast(root string) (files uint64, bytes uint64) {
	stack := []string{root}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		entries, err := enumDirFast(cur)
		if err != nil {
			continue
		}
		for i := range entries {
			d := &entries[i]
			name := syscall.UTF16ToString(d.FileName[:])
			if d.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
				continue
			}
			if d.FileAttributes&syscall.FILE_ATTRIBUTE_DIRECTORY != 0 {
				stack = append(stack, filepath.Join(cur, name))
				continue
			}
			files++
			bytes += uint64(d.FileSizeHigh)<<32 | uint64(d.FileSizeLow)
		}
	}
	return files, bytes
}

// NormalizeEngine validates the requested transfer engine name ("win32" or "robocopy").
func NormalizeEngine(s string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(s))
	switch v {
	case "", "win32", "parallel":
		return "win32", nil
	case "robocopy", "native":
		return "robocopy", nil
	default:
		return "", fmt.Errorf("unknown transfer engine %s (expected win32 or robocopy)", strconv.Quote(s))
	}
}
