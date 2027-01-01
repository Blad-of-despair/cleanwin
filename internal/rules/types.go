package rules

import (
	"fmt"
	"strings"
)

// Tier identifies the risk/rebuild cost of deleting matched files.
type Tier string

const (
	TierSafe      Tier = "safe"      // Tier 0: disposable leftovers (no meaningful downside)
	TierCache     Tier = "cache"     // Tier 1: re-downloadable tool/package caches
	TierReview    Tier = "review"    // Tier 2: large app-managed payloads; explicit --rule only
	TierProtected Tier = "protected" // Hard-blocked: never cleaned
)

// TierOrder defines display/sort precedence from safest to highest caution.
func (t Tier) Rank() int {
	switch t {
	case TierSafe:
		return 0
	case TierCache:
		return 1
	case TierReview:
		return 2
	case TierProtected:
		return 3
	default:
		return 9
	}
}

// ParseTier validates a tier string.
func ParseTier(s string) (Tier, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case string(TierSafe):
		return TierSafe, nil
	case string(TierCache):
		return TierCache, nil
	case string(TierReview):
		return TierReview, nil
	case string(TierProtected):
		return TierProtected, nil
	default:
		return "", fmt.Errorf("unknown tier %q (expected safe, cache, or review)", s)
	}
}

// Action specifies how matched targets are cleaned.
type Action string

const (
	ActionRemoveContents Action = "remove_contents"
	ActionRemoveDir      Action = "remove_dir"
)

// Rule defines a single declarative cleanup rule.
type Rule struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Tier             Tier     `json:"tier"`
	Scope            string   `json:"scope"` // "path" or "npm_orphan"
	Patterns         []string `json:"patterns"`
	NameRegex        string   `json:"name_regex,omitempty"`
	RequireSibling   bool     `json:"require_sibling,omitempty"` // For npm_orphan: require matching real package dir alongside staging dir
	MatchType        string   `json:"match_type,omitempty"`      // "any", "dir", "file"
	MinAgeHours      int      `json:"min_age_hours,omitempty"`
	Action           Action   `json:"action"`
	ProcessGuard     []string `json:"process_guard,omitempty"`
	RebuildNote      string   `json:"rebuild_note,omitempty"`
	CommandHint      string   `json:"command_hint,omitempty"`
	EnabledByDefault bool     `json:"enabled_by_default"`
}

// MatchTarget represents one concrete filesystem location matched by a Rule.
type MatchTarget struct {
	Path            string `json:"path"`
	AllowedRoot     string `json:"allowed_root"`
	ReclaimBytes    uint64 `json:"reclaim_bytes"`
	FileCount       uint64 `json:"file_count"`
	SkippedBytes    uint64 `json:"skipped_bytes,omitempty"`
	SkippedFiles    uint64 `json:"skipped_files,omitempty"`
	CloudFiles      uint64 `json:"cloud_files,omitempty"`
	DeniedDirs      uint64 `json:"denied_dirs,omitempty"`
	BlockedByReason string `json:"blocked_by,omitempty"`
}

// Finding aggregates all concrete matches for a single Rule.
type Finding struct {
	Rule         Rule          `json:"rule"`
	Targets      []MatchTarget `json:"targets"`
	ReclaimBytes uint64        `json:"reclaim_bytes"`
	SkippedBytes uint64        `json:"skipped_bytes,omitempty"`
	SkippedFiles uint64        `json:"skipped_files,omitempty"`
	FileCount    uint64        `json:"file_count"`
	Blocked      bool          `json:"blocked,omitempty"`
	BlockedNote  string        `json:"blocked_note,omitempty"`
}
