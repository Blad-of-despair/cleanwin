package report

import (
	"fmt"
	"io"
	"strings"

	"cleanwin/internal/analyzer"
	"cleanwin/internal/apps"
	"cleanwin/internal/cleaner"
	"cleanwin/internal/fileops"
	"cleanwin/internal/rules"
	"cleanwin/internal/scanner"
)

// ScanPayload is the unified output object for both text and JSON scan reports.
type ScanPayload struct {
	Mode      string              `json:"mode"`
	Backend   string              `json:"backend"`
	Root      string              `json:"root,omitempty"`
	ElapsedMs int64               `json:"elapsed_ms"`
	Stats     *scanner.ScanStats  `json:"stats,omitempty"`
	Breakdown *analyzer.Breakdown `json:"breakdown,omitempty"`
	Findings  []rules.Finding     `json:"findings"`
	Totals    TierTotals          `json:"totals"`
}

// TierTotals sums reclaimable bytes by safety tier.
type TierTotals struct {
	Safe   uint64 `json:"safe_bytes"`
	Cache  uint64 `json:"cache_bytes"`
	Review uint64 `json:"review_bytes"`
}

// ComputeTotals aggregates reclaimable bytes by tier across findings.
func ComputeTotals(findings []rules.Finding) TierTotals {
	var t TierTotals
	for _, f := range findings {
		switch f.Rule.Tier {
		case rules.TierSafe:
			t.Safe += f.ReclaimBytes
		case rules.TierCache:
			t.Cache += f.ReclaimBytes
		case rules.TierReview:
			t.Review += f.ReclaimBytes
		}
	}
	return t
}

// WriteScanText prints a clean, tier-grouped scan report.
func WriteScanText(w io.Writer, p ScanPayload) {
	secs := float64(p.ElapsedMs) / 1000.0
	if p.Root != "" && p.Stats != nil {
		fmt.Fprintf(w, "Scan completed in %.2fs (backend: %s | root: %s | %d files, %d dirs, %s)\n",
			secs, p.Backend, p.Root, p.Stats.Files, p.Stats.Dirs, FormatBytes(p.Stats.TotalBytes))
		if p.Stats.DeniedDirs > 0 || p.Stats.CloudFiles > 0 {
			fmt.Fprintf(w, "Notes: %d access-denied dirs skipped | %d cloud placeholder files excluded\n",
				p.Stats.DeniedDirs, p.Stats.CloudFiles)
		}
	} else {
		fmt.Fprintf(w, "Scan completed in %.2fs (backend: %s)\n", secs, p.Backend)
	}

	if p.Breakdown != nil {
		if len(p.Breakdown.TopDirs) > 0 {
			fmt.Fprintln(w, "\nTOP DIRECTORIES")
			for _, d := range p.Breakdown.TopDirs {
				fmt.Fprintf(w, "  %9s  %5.1f%%  %s\n", FormatBytes(d.Size), d.SharePct, d.Path)
			}
		}
		if len(p.Breakdown.LargestFiles) > 0 {
			fmt.Fprintln(w, "\nLARGEST FILES")
			for _, f := range p.Breakdown.LargestFiles {
				fmt.Fprintf(w, "  %9s  %5.1f%%  %s\n", FormatBytes(f.Size), f.SharePct, f.Path)
			}
		}
		if len(p.Breakdown.TopExts) > 0 {
			fmt.Fprintln(w, "\nTOP EXTENSIONS")
			for _, e := range p.Breakdown.TopExts {
				fmt.Fprintf(w, "  %9s  %5.1f%%  %-12s (%d files)\n", FormatBytes(e.Size), e.SharePct, e.Extension, e.FileCount)
			}
		}
	}

	tierSections := []struct {
		tier  rules.Tier
		title string
		total uint64
	}{
		{rules.TierSafe, "TIER 0 — SAFE TO DELETE", p.Totals.Safe},
		{rules.TierCache, "TIER 1 — RE-DOWNLOADABLE CACHE", p.Totals.Cache},
		{rules.TierReview, "TIER 2 — REVIEW REQUIRED", p.Totals.Review},
	}

	for _, sec := range tierSections {
		var group []rules.Finding
		for _, f := range p.Findings {
			if f.Rule.Tier == sec.tier {
				group = append(group, f)
			}
		}
		if len(group) == 0 {
			continue
		}
		fmt.Fprintf(w, "\n%s (%s reclaimable)\n", sec.title, FormatBytes(sec.total))
		for _, f := range group {
			tag := "[" + string(f.Rule.Tier) + "]"
			if len(f.Targets) == 0 {
				fmt.Fprintf(w, "  %-8s %-24s %9s\n", tag, f.Rule.ID, FormatBytes(0))
				continue
			}
			for _, t := range f.Targets {
				var notes []string
				if t.BlockedByReason != "" {
					notes = append(notes, "blocked: "+t.BlockedByReason)
				}
				if t.SkippedBytes > 0 {
					notes = append(notes, fmt.Sprintf("skipped %s recent/locked", FormatBytes(t.SkippedBytes)))
				}
				if t.CloudFiles > 0 {
					notes = append(notes, fmt.Sprintf("%d cloud placeholders", t.CloudFiles))
				}
				suffix := ""
				if len(notes) > 0 {
					suffix = "  (" + strings.Join(notes, ", ") + ")"
				}
				fmt.Fprintf(w, "  %-8s %-24s %9s  %s%s\n",
					tag, f.Rule.ID, FormatBytes(t.ReclaimBytes), ShortenPath(t.Path), suffix)
			}
		}
	}

	fmt.Fprintf(w, "\nSummary: %s safe | %s cache | %s review\n",
		FormatBytes(p.Totals.Safe), FormatBytes(p.Totals.Cache), FormatBytes(p.Totals.Review))
	fmt.Fprintln(w, "Next:    cleanwin clean --tier safe          (preview)")
	fmt.Fprintln(w, "         cleanwin clean --tier safe --apply  (delete)")
}

// WriteCleanText prints a dry-run plan or execution summary.
func WriteCleanText(w io.Writer, s cleaner.Summary) {
	if s.DryRun {
		fmt.Fprintln(w, "DRY RUN — no files were deleted. Pass --apply to execute.")
	} else if s.Recycled {
		fmt.Fprintln(w, "CLEAN COMPLETED (sent to Recycle Bin)")
	} else {
		fmt.Fprintln(w, "CLEAN COMPLETED (permanent delete)")
	}
	fmt.Fprintln(w)

	for _, r := range s.Results {
		state := "PLAN"
		if !s.DryRun {
			state = "DONE"
		}
		if r.Blocked {
			state = "SKIP"
		} else if r.Error != "" && r.DeletedBytes == 0 {
			state = "WARN"
		}
		line := fmt.Sprintf("  [%s] %-8s %-24s %9s  %s",
			state, r.Tier, r.RuleID, FormatBytes(r.DeletedBytes), ShortenPath(r.Path))
		if r.SkippedBytes > 0 {
			line += fmt.Sprintf("  (skipped %s)", FormatBytes(r.SkippedBytes))
		}
		if r.Error != "" {
			line += fmt.Sprintf("  [%s]", r.Error)
		}
		fmt.Fprintln(w, line)
	}

	label := "Would reclaim"
	if !s.DryRun {
		label = "Reclaimed"
	}
	fmt.Fprintf(w, "\n%s: %s", label, FormatBytes(s.DeletedBytes))
	if !s.DryRun {
		fmt.Fprintf(w, " (%d files)", s.DeletedFiles)
	}
	if s.SkippedBytes > 0 {
		fmt.Fprintf(w, " | Skipped: %s", FormatBytes(s.SkippedBytes))
	}
	fmt.Fprintln(w)
	if s.AuditLogPath != "" {
		fmt.Fprintf(w, "Audit log: %s\n", s.AuditLogPath)
	}
}

// WriteRulesText prints the rule catalog table.
func WriteRulesText(w io.Writer, list []rules.Rule) {
	fmt.Fprintf(w, "%-24s %-8s %-16s %6s  %s\n", "RULE ID", "TIER", "ACTION", "MINAGE", "DESCRIPTION")
	fmt.Fprintln(w, strings.Repeat("-", 92))
	for _, r := range list {
		age := "-"
		if r.MinAgeHours > 0 {
			age = fmt.Sprintf("%dh", r.MinAgeHours)
		}
		fmt.Fprintf(w, "%-24s %-8s %-16s %6s  %s\n", r.ID, r.Tier, r.Action, age, r.Name)
		if r.CommandHint != "" {
			fmt.Fprintf(w, "%-24s %-8s %-16s %6s  Hint: %s\n", "", "", "", "", r.CommandHint)
		}
	}
}

// WriteAppsText renders a Reported vs Actual storage usage table for installed apps.
func WriteAppsText(w io.Writer, rep apps.Report, limit int) {
	secs := float64(rep.ElapsedMs) / 1000.0
	fmt.Fprintf(w, "Analyzed %d installed apps in %.2fs (root: %s)\n", rep.AppCount, secs, rep.Root)
	fmt.Fprintf(w, "Totals: %s reported by Windows | %s actual detected on disk | %d apps had no size reported\n\n",
		FormatBytes(rep.TotalReported), FormatBytes(rep.TotalActual), rep.MissingReports)

	fmt.Fprintf(w, "%-34s %10s %10s %11s  %s\n", "APPLICATION", "REPORTED", "ACTUAL", "DIFF", "BREAKDOWN")
	fmt.Fprintln(w, strings.Repeat("-", 98))

	shown := rep.Apps
	if limit > 0 && len(shown) > limit {
		shown = shown[:limit]
	}
	for _, a := range shown {
		name := a.Name
		if len(name) > 34 {
			name = name[:31] + "..."
		}
		repStr := FormatBytes(a.ReportedBytes)
		if a.ReportedBytes == 0 {
			repStr = "(none)"
		}
		diffStr := formatSignedBytes(a.DiffBytes)
		var parts []string
		if a.ProgramBytes > 0 {
			parts = append(parts, "prog "+FormatBytes(a.ProgramBytes))
		}
		if a.DataBytes > 0 {
			parts = append(parts, "data "+FormatBytes(a.DataBytes))
		}
		bd := strings.Join(parts, " + ")
		if bd == "" {
			bd = "(no matching path)"
		}
		fmt.Fprintf(w, "%-34s %10s %10s %11s  %s\n", name, repStr, FormatBytes(a.ActualBytes), diffStr, bd)
	}
}

func formatSignedBytes(d int64) string {
	if d == 0 {
		return "0 B"
	}
	if d > 0 {
		return "+" + FormatBytes(uint64(d))
	}
	return "-" + FormatBytes(uint64(-d))
}

// WriteSearchText prints fast search matches.
func WriteSearchText(w io.Writer, res fileops.SearchResult) {
	fmt.Fprintf(w, "Found %d match(es) for %q under %s (search: %.1fms)\n\n",
		res.TotalMatches, res.Query, res.Root, res.SearchMs)
	if len(res.Hits) == 0 {
		return
	}
	for _, h := range res.Hits {
		kind := "FILE"
		if h.IsDir {
			kind = "DIR "
		}
		fmt.Fprintf(w, "  %s  %9s  %s\n", kind, FormatBytes(h.Size), h.Path)
	}
	if res.TotalMatches > len(res.Hits) {
		fmt.Fprintf(w, "\nShowing top %d of %d matches (pass --limit to show more)\n", len(res.Hits), res.TotalMatches)
	}
}

// WriteCategoriesText prints mutually exclusive storage buckets.
func WriteCategoriesText(w io.Writer, rep fileops.CategoriesReport) {
	fmt.Fprintf(w, "Storage categories under %s (%s across %d files)\n\n",
		rep.Root, FormatBytes(rep.TotalBytes), rep.TotalFiles)
	fmt.Fprintf(w, "%-32s %10s %7s %10s  %s\n", "CATEGORY", "SIZE", "SHARE", "FILES", "INCLUDES")
	fmt.Fprintln(w, strings.Repeat("-", 98))
	for _, c := range rep.Categories {
		fmt.Fprintf(w, "%-32s %10s %6.1f%% %10d  %s\n",
			c.Name, FormatBytes(c.Size), c.SharePct, c.FileCount, c.Note)
	}
}

// WriteDupesText prints duplicate file groups sorted by wasted bytes.
func WriteDupesText(w io.Writer, rep fileops.DupeReport) {
	fmt.Fprintf(w, "Duplicate scan under %s (min: %s | %.2fs)\n",
		rep.Root, FormatBytes(rep.MinSize), float64(rep.ElapsedMs)/1000.0)
	fmt.Fprintf(w, "Funnel: %d size matches -> %d partial-hash matches -> %d confirmed groups (%s wasted)\n\n",
		rep.SizeCandidates, rep.PartialCandidates, rep.TotalGroups, FormatBytes(rep.TotalWastedBytes))
	for i, g := range rep.Groups {
		fmt.Fprintf(w, "[%d] %s each x %d copies  (wasted: %s, sha256: %s...)\n",
			i+1, FormatBytes(g.Size), len(g.Paths), FormatBytes(g.WastedBytes), g.Hash[:12])
		for _, p := range g.Paths {
			fmt.Fprintf(w, "      %s\n", p)
		}
	}
	if rep.TotalGroups == 0 {
		fmt.Fprintln(w, "No duplicate files found above threshold.")
	}
}

// WriteTransferText prints the final summary for cp/mv operations.
func WriteTransferText(w io.Writer, rep fileops.TransferReport) {
	fmt.Fprintf(w, "TRANSFER COMPLETED (%s | workers: %d | %.2fs)\n",
		rep.Mode, rep.Workers, float64(rep.ElapsedMs)/1000.0)
	fmt.Fprintf(w, "  From:    %s\n", rep.Src)
	fmt.Fprintf(w, "  To:      %s\n", rep.Dst)
	fmt.Fprintf(w, "  Copied:  %d files (%s) at %s/s\n",
		rep.FilesCopied, FormatBytes(rep.BytesCopied), FormatBytes(uint64(rep.AvgBytesPerS)))
	if rep.Verified {
		fmt.Fprintln(w, "  Verify:  SHA-256 verified")
	}
	if rep.FilesSkipped > 0 {
		fmt.Fprintf(w, "  Skipped: %d files (conflict policy)\n", rep.FilesSkipped)
	}
	if rep.FilesFailed > 0 {
		fmt.Fprintf(w, "  Failed:  %d files\n", rep.FilesFailed)
		for _, s := range rep.FailedSamples {
			fmt.Fprintf(w, "    - %s\n", s)
		}
	}
}

// WriteProjectsText renders dev-project build/dependency folders sorted largest-first.
func WriteProjectsText(w io.Writer, rep fileops.ProjectsReport, limit int) {
	fmt.Fprintf(w, "Dev project bloat under %s (%s total | %s stale >= %dd)\n\n",
		rep.Root, FormatBytes(rep.TotalBytes), FormatBytes(rep.StaleBytes), rep.OlderThanDay)
	if len(rep.Artifacts) == 0 {
		fmt.Fprintln(w, "No project build/dependency folders found.")
		return
	}
	fmt.Fprintf(w, "%-14s %9s %6s  %-7s  %s\n", "KIND", "SIZE", "AGE", "STATE", "PATH")
	fmt.Fprintln(w, strings.Repeat("-", 96))
	shown := rep.Artifacts
	if limit > 0 && len(shown) > limit {
		shown = shown[:limit]
	}
	for _, a := range shown {
		state := "active"
		if a.Stale {
			state = "stale"
		}
		fmt.Fprintf(w, "%-14s %9s %5dd  %-7s  %s\n", a.Kind, FormatBytes(a.Size), a.AgeDays, state, a.Path)
	}
}

// WriteTidyText renders empty directories and broken shortcuts (read-only).
func WriteTidyText(w io.Writer, rep fileops.TidyReport) {
	fmt.Fprintf(w, "Tidy report under %s (%d empty dirs | %d broken shortcuts)\n",
		rep.Root, len(rep.EmptyDirs), len(rep.BrokenShortcuts))
	if len(rep.EmptyDirs) > 0 {
		fmt.Fprintln(w, "\nEMPTY DIRECTORIES")
		for _, d := range rep.EmptyDirs {
			fmt.Fprintf(w, "  %s\n", d)
		}
	}
	if len(rep.BrokenShortcuts) > 0 {
		fmt.Fprintln(w, "\nBROKEN SHORTCUTS")
		for _, b := range rep.BrokenShortcuts {
			fmt.Fprintf(w, "  %s  ->  %s\n", b.Path, b.Target)
		}
	}
}
