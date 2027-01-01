//go:build windows

package cleaner

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cleanwin/internal/rules"
)

// Options configures a clean execution (dry-run by default).
type Options struct {
	Apply       bool
	Recycle     bool
	Now         time.Time
	AuditLogDir string // Defaults to %LOCALAPPDATA%\cleanwin\logs when Apply is true.
}

// ActionResult records the outcome for one matched target.
type ActionResult struct {
	RuleID       string `json:"rule_id"`
	Tier         string `json:"tier"`
	Path         string `json:"path"`
	Action       string `json:"action"`
	DryRun       bool   `json:"dry_run"`
	Recycled     bool   `json:"recycled,omitempty"`
	DeletedBytes uint64 `json:"deleted_bytes"`
	DeletedFiles uint64 `json:"deleted_files"`
	SkippedBytes uint64 `json:"skipped_bytes,omitempty"`
	SkippedFiles uint64 `json:"skipped_files,omitempty"`
	Blocked      bool   `json:"blocked,omitempty"`
	Error        string `json:"error,omitempty"`
}

// Summary aggregates the outcome of a clean run.
type Summary struct {
	Timestamp    time.Time      `json:"timestamp"`
	DryRun       bool           `json:"dry_run"`
	Recycled     bool           `json:"recycled,omitempty"`
	DeletedBytes uint64         `json:"deleted_bytes"`
	DeletedFiles uint64         `json:"deleted_files"`
	SkippedBytes uint64         `json:"skipped_bytes,omitempty"`
	SkippedFiles uint64         `json:"skipped_files,omitempty"`
	AuditLogPath string         `json:"audit_log_path,omitempty"`
	Results      []ActionResult `json:"results"`
}

// Execute runs the safe-deletion pipeline over matched findings.
// When opts.Apply is false (the default), nothing on disk is modified.
func Execute(ctx context.Context, findings []rules.Finding, opts Options) (Summary, error) {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	summary := Summary{
		Timestamp: now,
		DryRun:    !opts.Apply,
		Recycled:  opts.Recycle,
		Results:   make([]ActionResult, 0, len(findings)),
	}

	// Re-check running processes right before deletion to reduce TOCTOU risk.
	var procs map[string]bool
	if opts.Apply {
		if p, err := rules.RunningProcesses(); err == nil {
			procs = p
		}
	}

	for _, f := range findings {
		if err := ctx.Err(); err != nil {
			return summary, err
		}
		if f.Rule.Tier == rules.TierProtected {
			continue
		}

		for _, t := range f.Targets {
			res := ActionResult{
				RuleID: f.Rule.ID,
				Tier:   string(f.Rule.Tier),
				Path:   t.Path,
				Action: string(f.Rule.Action),
				DryRun: !opts.Apply,
			}

			if f.Blocked {
				res.Blocked = true
				res.Error = f.BlockedNote
				res.SkippedBytes = t.ReclaimBytes + t.SkippedBytes
				res.SkippedFiles = t.FileCount
				summary.SkippedBytes += res.SkippedBytes
				summary.SkippedFiles += res.SkippedFiles
				summary.Results = append(summary.Results, res)
				continue
			}

			if !opts.Apply {
				res.DeletedBytes = t.ReclaimBytes
				res.SkippedBytes = t.SkippedBytes
				res.SkippedFiles = t.SkippedFiles
				summary.DeletedBytes += res.DeletedBytes
				summary.SkippedBytes += res.SkippedBytes
				summary.SkippedFiles += res.SkippedFiles
				summary.Results = append(summary.Results, res)
				continue
			}

			// Re-verify process guard immediately before deleting.
			if blockedProc := checkProcessGuard(f.Rule.ProcessGuard, procs); blockedProc != "" {
				res.Blocked = true
				res.Error = blockedProc + " is currently running"
				res.SkippedBytes = t.ReclaimBytes + t.SkippedBytes
				res.SkippedFiles = t.FileCount
				summary.SkippedBytes += res.SkippedBytes
				summary.SkippedFiles += res.SkippedFiles
				summary.Results = append(summary.Results, res)
				continue
			}

			// Re-verify canonical containment and non-symlink status.
			if err := verifyTargetSafety(t.Path, t.AllowedRoot); err != nil {
				res.Blocked = true
				res.Error = err.Error()
				res.SkippedBytes = t.ReclaimBytes + t.SkippedBytes
				res.SkippedFiles = t.FileCount
				summary.SkippedBytes += res.SkippedBytes
				summary.SkippedFiles += res.SkippedFiles
				summary.Results = append(summary.Results, res)
				continue
			}

			var cutoff time.Time
			if f.Rule.MinAgeHours > 0 {
				cutoff = now.Add(-time.Duration(f.Rule.MinAgeHours) * time.Hour)
			}

			if opts.Recycle && f.Rule.Action == rules.ActionRemoveDir {
				if !cutoff.IsZero() && dirHasNewerFile(t.Path, cutoff) {
					res.SkippedBytes = t.ReclaimBytes
					res.SkippedFiles = t.FileCount
					res.Error = "directory modified within min_age_hours"
				} else if err := moveToRecycleBin(t.Path); err != nil {
					res.Error = err.Error()
					res.SkippedBytes = t.ReclaimBytes
					res.SkippedFiles = t.FileCount
				} else {
					res.Recycled = true
					res.DeletedBytes = t.ReclaimBytes
					res.DeletedFiles = t.FileCount
				}
			} else if f.Rule.Action == rules.ActionRemoveDir {
				if !cutoff.IsZero() && dirHasNewerFile(t.Path, cutoff) {
					res.SkippedBytes = t.ReclaimBytes
					res.SkippedFiles = t.FileCount
					res.Error = "directory modified within min_age_hours"
				} else {
					db, df, sb, sf := removeDirSafely(ctx, t.Path, true)
					res.DeletedBytes = db
					res.DeletedFiles = df
					res.SkippedBytes = sb
					res.SkippedFiles = sf
				}
			} else {
				db, df, sb, sf := removeContentsSafely(ctx, t.Path, cutoff, opts.Recycle)
				res.Recycled = opts.Recycle
				res.DeletedBytes = db
				res.DeletedFiles = df
				res.SkippedBytes = sb
				res.SkippedFiles = sf
			}

			summary.DeletedBytes += res.DeletedBytes
			summary.DeletedFiles += res.DeletedFiles
			summary.SkippedBytes += res.SkippedBytes
			summary.SkippedFiles += res.SkippedFiles
			summary.Results = append(summary.Results, res)
		}
	}

	if opts.Apply {
		if logPath, err := writeAuditLog(opts.AuditLogDir, summary); err == nil {
			summary.AuditLogPath = logPath
		}
	}
	return summary, nil
}

func checkProcessGuard(guards []string, running map[string]bool) string {
	for _, g := range guards {
		if running[strings.ToLower(g)] {
			return g
		}
	}
	return ""
}

func verifyTargetSafety(target, allowedRoot string) error {
	cleanTarget := filepath.Clean(target)
	cleanRoot := filepath.Clean(allowedRoot)

	// Refuse drive roots and protected OS/user-data paths unconditionally.
	if filepath.Dir(cleanTarget) == cleanTarget {
		return fmt.Errorf("refusing to clean drive root %s", cleanTarget)
	}
	if blocked, reason := isProtectedPath(cleanTarget); blocked {
		return fmt.Errorf("refusing protected %s (%s)", reason, cleanTarget)
	}

	fi, err := os.Lstat(cleanTarget)
	if err != nil {
		return fmt.Errorf("target inaccessible: %w", err)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing symlink/junction target %s", cleanTarget)
	}

	absTarget, err := filepath.Abs(cleanTarget)
	if err != nil {
		return err
	}
	absRoot, err := filepath.Abs(cleanRoot)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(normalizeWinPath(absRoot), normalizeWinPath(absTarget))
	if err != nil || rel == ".." || strings.HasPrefix(rel, `..\`) {
		return fmt.Errorf("target %s escapes allowed root %s", cleanTarget, cleanRoot)
	}

	// Resolve symlinks/junctions on parent directories too so redirected paths cannot escape.
	if err := verifyResolvedContainment(absTarget, absRoot); err != nil {
		return err
	}
	return nil
}

func dirHasNewerFile(root string, cutoff time.Time) bool {
	if fi, err := os.Lstat(root); err == nil && !fi.ModTime().Before(cutoff) {
		return true
	}
	newer := false
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if info, iErr := d.Info(); iErr == nil && !info.ModTime().Before(cutoff) {
			newer = true
			return filepath.SkipAll
		}
		return nil
	})
	return newer
}

func removeContentsSafely(ctx context.Context, root string, cutoff time.Time, recycle bool) (delBytes, delFiles, skipBytes, skipFiles uint64) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0, 0, 0, 0
	}
	for _, e := range entries {
		if ctx.Err() != nil {
			return
		}
		child := filepath.Join(root, e.Name())
		fi, lErr := os.Lstat(child)
		if lErr != nil {
			continue
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if fi.IsDir() {
			if recycle && cutoff.IsZero() {
				if err := moveToRecycleBin(child); err == nil {
					continue
				}
			}
			db, df, sb, sf := removeDirChildren(ctx, child, cutoff, recycle)
			delBytes += db
			delFiles += df
			skipBytes += sb
			skipFiles += sf
			// Remove the directory itself only if it is now empty.
			if sb == 0 && sf == 0 {
				_ = os.Remove(child)
			}
		} else {
			sz := uint64(fi.Size())
			if !cutoff.IsZero() && !fi.ModTime().Before(cutoff) {
				skipBytes += sz
				skipFiles++
				continue
			}
			var rmErr error
			if recycle {
				rmErr = moveToRecycleBin(child)
			} else {
				rmErr = os.Remove(child)
			}
			if rmErr != nil {
				skipBytes += sz
				skipFiles++
			} else {
				delBytes += sz
				delFiles++
			}
		}
	}
	return
}

func removeDirChildren(ctx context.Context, dir string, cutoff time.Time, recycle bool) (delBytes, delFiles, skipBytes, skipFiles uint64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0, 0, 1
	}
	for _, e := range entries {
		if ctx.Err() != nil {
			return
		}
		child := filepath.Join(dir, e.Name())
		fi, lErr := os.Lstat(child)
		if lErr != nil {
			continue
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if fi.IsDir() {
			db, df, sb, sf := removeDirChildren(ctx, child, cutoff, recycle)
			delBytes += db
			delFiles += df
			skipBytes += sb
			skipFiles += sf
			if sb == 0 && sf == 0 {
				_ = os.Remove(child)
			}
		} else {
			sz := uint64(fi.Size())
			if !cutoff.IsZero() && !fi.ModTime().Before(cutoff) {
				skipBytes += sz
				skipFiles++
				continue
			}
			var rmErr error
			if recycle {
				rmErr = moveToRecycleBin(child)
			} else {
				rmErr = os.Remove(child)
			}
			if rmErr != nil {
				skipBytes += sz
				skipFiles++
			} else {
				delBytes += sz
				delFiles++
			}
		}
	}
	return
}

func removeDirSafely(ctx context.Context, dir string, removeSelf bool) (delBytes, delFiles, skipBytes, skipFiles uint64) {
	db, df, sb, sf := removeDirChildren(ctx, dir, time.Time{}, false)
	if removeSelf && sb == 0 && sf == 0 {
		if err := os.Remove(dir); err != nil {
			sf++
		}
	}
	return db, df, sb, sf
}

func writeAuditLog(dir string, summary Summary) (string, error) {
	if dir == "" {
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			return "", fmt.Errorf("LOCALAPPDATA not set")
		}
		dir = filepath.Join(base, "cleanwin", "logs")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := fmt.Sprintf("clean-%s.json", summary.Timestamp.Format("20060102-150405"))
	path := filepath.Join(dir, name)
	data, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", err
	}
	return path, nil
}
