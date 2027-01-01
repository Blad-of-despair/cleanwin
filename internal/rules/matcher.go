//go:build windows

package rules

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"cleanwin/internal/scanner"
)

//go:embed rules.json
var embeddedRulesJSON []byte

// LoadEmbedded parses the compiled-in default rule catalog.
func LoadEmbedded() ([]Rule, error) {
	return parseRules(embeddedRulesJSON)
}

// LoadWithOverrides loads embedded rules and merges optional JSON overrides by rule ID.
func LoadWithOverrides(overridePath string) ([]Rule, error) {
	base, err := LoadEmbedded()
	if err != nil {
		return nil, err
	}
	if overridePath == "" {
		return base, nil
	}
	raw, err := os.ReadFile(overridePath)
	if err != nil {
		if os.IsNotExist(err) {
			return base, nil
		}
		return nil, fmt.Errorf("read override rules %s: %w", overridePath, err)
	}
	overrides, err := parseRules(raw)
	if err != nil {
		return nil, fmt.Errorf("parse override rules %s: %w", overridePath, err)
	}
	byID := make(map[string]int, len(base))
	for i, r := range base {
		byID[r.ID] = i
	}
	for _, ov := range overrides {
		if idx, ok := byID[ov.ID]; ok {
			base[idx] = ov
		} else {
			byID[ov.ID] = len(base)
			base = append(base, ov)
		}
	}
	return base, nil
}

func parseRules(data []byte) ([]Rule, error) {
	var list []Rule
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(list))
	for i := range list {
		r := &list[i]
		if r.ID == "" {
			return nil, fmt.Errorf("rule at index %d has empty id", i)
		}
		if seen[r.ID] {
			return nil, fmt.Errorf("duplicate rule id %q", r.ID)
		}
		seen[r.ID] = true
		if _, err := ParseTier(string(r.Tier)); err != nil {
			return nil, fmt.Errorf("rule %q: %w", r.ID, err)
		}
		if r.Scope == "" {
			r.Scope = "path"
		}
		if r.Action == "" {
			r.Action = ActionRemoveContents
		}
		if r.NameRegex != "" {
			if _, err := regexp.Compile(r.NameRegex); err != nil {
				return nil, fmt.Errorf("rule %q invalid name_regex: %w", r.ID, err)
			}
		}
	}
	return list, nil
}

// ExpandEnv expands Windows %VAR% placeholders in a rule pattern.
func ExpandEnv(pattern string) string {
	var b strings.Builder
	b.Grow(len(pattern) + 16)
	i := 0
	for i < len(pattern) {
		if pattern[i] == '%' {
			end := strings.IndexByte(pattern[i+1:], '%')
			if end > 0 {
				key := pattern[i+1 : i+1+end]
				if val, ok := os.LookupEnv(key); ok && val != "" {
					b.WriteString(val)
					i += end + 2
					continue
				}
			}
		}
		b.WriteByte(pattern[i])
		i++
	}
	return filepath.Clean(b.String())
}

// MatchOptions configures rule evaluation.
type MatchOptions struct {
	Now            time.Time
	IncludeEmpty   bool
	TierFilter     map[Tier]bool
	RuleIDFilter   map[string]bool
	RunningProcs   map[string]bool // Optional pre-fetched process map
	IgnoreDisabled bool
}

// Evaluate inspects all matching locations for the provided rules and returns sorted Findings.
func Evaluate(ctx context.Context, list []Rule, opts MatchOptions) ([]Finding, error) {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	procs := opts.RunningProcs
	if procs == nil {
		if p, err := RunningProcesses(); err == nil {
			procs = p
		} else {
			procs = map[string]bool{}
		}
	}

	findings := make([]Finding, 0, len(list))
	for _, r := range list {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if r.Tier == TierProtected {
			continue
		}
		if !opts.IgnoreDisabled && !r.EnabledByDefault && !opts.RuleIDFilter[r.ID] {
			continue
		}
		if len(opts.RuleIDFilter) > 0 && !opts.RuleIDFilter[r.ID] {
			continue
		}
		if len(opts.TierFilter) > 0 && !opts.TierFilter[r.Tier] {
			continue
		}

		f := Finding{Rule: r}

		// Process guard check.
		for _, proc := range r.ProcessGuard {
			if procs[strings.ToLower(proc)] {
				f.Blocked = true
				f.BlockedNote = fmt.Sprintf("%s is currently running", proc)
				break
			}
		}

		var cutoff time.Time
		if r.MinAgeHours > 0 {
			cutoff = now.Add(-time.Duration(r.MinAgeHours) * time.Hour)
		}

		switch r.Scope {
		case "npm_orphan":
			targets, err := matchNPMOrphans(ctx, r, cutoff, now)
			if err != nil {
				return nil, err
			}
			f.Targets = targets
		default:
			targets, err := matchDirectPaths(ctx, r, cutoff)
			if err != nil {
				return nil, err
			}
			f.Targets = targets
		}

		for i := range f.Targets {
			if f.Blocked {
				f.Targets[i].BlockedByReason = f.BlockedNote
			}
			f.ReclaimBytes += f.Targets[i].ReclaimBytes
			f.SkippedBytes += f.Targets[i].SkippedBytes
			f.SkippedFiles += f.Targets[i].SkippedFiles
			f.FileCount += f.Targets[i].FileCount
		}

		if len(f.Targets) > 0 || opts.IncludeEmpty {
			findings = append(findings, f)
		}
	}

	sort.Slice(findings, func(i, j int) bool {
		if findings[i].Rule.Tier.Rank() != findings[j].Rule.Tier.Rank() {
			return findings[i].Rule.Tier.Rank() < findings[j].Rule.Tier.Rank()
		}
		if findings[i].ReclaimBytes != findings[j].ReclaimBytes {
			return findings[i].ReclaimBytes > findings[j].ReclaimBytes
		}
		return findings[i].Rule.ID < findings[j].Rule.ID
	})
	return findings, nil
}

func matchDirectPaths(ctx context.Context, r Rule, cutoff time.Time) ([]MatchTarget, error) {
	seen := make(map[string]bool)
	var out []MatchTarget
	for _, raw := range r.Patterns {
		if strings.Contains(raw, "%") {
			expanded := ExpandEnv(raw)
			if strings.Contains(expanded, "%") {
				continue // Unset env var; skip safely.
			}
			raw = expanded
		}
		clean := filepath.Clean(raw)
		key := strings.ToLower(clean)
		if seen[key] {
			continue
		}
		seen[key] = true

		fi, err := os.Lstat(clean)
		if err != nil {
			continue
		}
		// Never follow a symlink/junction root.
		if fi.Mode()&os.ModeSymlink != 0 {
			continue
		}
		summary, err := scanner.MeasureDir(ctx, clean, cutoff)
		if err != nil {
			continue
		}
		if summary.TotalBytes == 0 && summary.SkippedBytes == 0 && summary.FileCount == 0 {
			continue
		}
		out = append(out, MatchTarget{
			Path:         clean,
			AllowedRoot:  clean,
			ReclaimBytes: summary.TotalBytes,
			FileCount:    summary.FileCount,
			SkippedBytes: summary.SkippedBytes,
			SkippedFiles: summary.SkippedFiles,
			CloudFiles:   summary.CloudFiles,
			DeniedDirs:   summary.DeniedDirs,
		})
	}
	return out, nil
}

// matchNPMOrphans inspects immediate children and @scope/* children of node_modules roots
// without crawling arbitrarily deep inside installed packages.
func matchNPMOrphans(ctx context.Context, r Rule, cutoff time.Time, now time.Time) ([]MatchTarget, error) {
	rx, err := regexp.Compile(r.NameRegex)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	var out []MatchTarget

	inspectDir := func(root, candidate string) {
		key := strings.ToLower(candidate)
		if seen[key] {
			return
		}
		seen[key] = true

		fi, err := os.Lstat(candidate)
		if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			return
		}
		if r.RequireSibling && !hasMatchingSibling(candidate) {
			return
		}
		summary, err := scanner.MeasureDir(ctx, candidate, time.Time{})
		if err != nil {
			return
		}
		total := summary.TotalBytes
		var skippedBytes, skippedFiles uint64
		// For remove_dir, check both dir modtime and newest child modtime against cutoff.
		newest := fi.ModTime()
		if !summary.NewestMod.IsZero() && summary.NewestMod.After(newest) {
			newest = summary.NewestMod
		}
		if !cutoff.IsZero() && !newest.Before(cutoff) {
			skippedBytes = total
			skippedFiles = summary.FileCount
			total = 0
		}
		_ = now
		out = append(out, MatchTarget{
			Path:         candidate,
			AllowedRoot:  root,
			ReclaimBytes: total,
			FileCount:    summary.FileCount,
			SkippedBytes: skippedBytes,
			SkippedFiles: skippedFiles,
			DeniedDirs:   summary.DeniedDirs,
		})
	}

	for _, raw := range r.Patterns {
		root := ExpandEnv(raw)
		if strings.Contains(root, "%") {
			continue
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			name := e.Name()
			if !e.IsDir() {
				continue
			}
			full := filepath.Join(root, name)
			if rx.MatchString(name) {
				inspectDir(root, full)
				continue
			}
			if strings.HasPrefix(name, "@") {
				scoped, err := os.ReadDir(full)
				if err != nil {
					continue
				}
				for _, se := range scoped {
					if se.IsDir() && rx.MatchString(se.Name()) {
						inspectDir(root, filepath.Join(full, se.Name()))
					}
				}
			}
		}
	}
	return out, nil
}

// hasMatchingSibling derives the real package name from an npm staging directory
// (e.g. ".claude-code-RGUjEX2p" -> "claude-code") and checks that it exists alongside it.
func hasMatchingSibling(candidate string) bool {
	base := filepath.Base(candidate)
	if !strings.HasPrefix(base, ".") || len(base) <= 10 {
		return false
	}
	stripped := base[1:]
	if stripped[len(stripped)-9] != '-' {
		return false
	}
	pkgName := stripped[:len(stripped)-9]
	if pkgName == "" {
		return false
	}
	sib := filepath.Join(filepath.Dir(candidate), pkgName)
	fi, err := os.Stat(sib)
	return err == nil && fi.IsDir()
}
