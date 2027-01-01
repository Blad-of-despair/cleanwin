package report

import (
	"fmt"
	"io"
	"strings"

	"cleanwin/internal/analyzer"
	"cleanwin/internal/apps"
	"cleanwin/internal/cleaner"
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
