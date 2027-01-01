//go:build windows

package rules

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadEmbeddedValid(t *testing.T) {
	list, err := LoadEmbedded()
	if err != nil {
		t.Fatalf("LoadEmbedded failed: %v", err)
	}
	if len(list) < 10 {
		t.Fatalf("expected at least 10 built-in rules, got %d", len(list))
	}
	ids := map[string]Tier{}
	for _, r := range list {
		ids[r.ID] = r.Tier
	}
	want := map[string]Tier{
		"vscode-cached-vsix":  TierSafe,
		"windows-crash-dumps": TierSafe,
		"user-temp":           TierSafe,
		"npm-orphaned-temp":   TierSafe,
		"npm-cache":           TierCache,
		"playwright-browsers": TierCache,
		"claude-vm-bundles":   TierReview,
	}
	for id, tier := range want {
		got, ok := ids[id]
		if !ok || got != tier {
			t.Fatalf("rule %q: expected tier %s, got %s (present=%v)", id, tier, got, ok)
		}
	}
}

func TestMatchNPMOrphansScopedAndAgeGuard(t *testing.T) {
	root := t.TempDir()
	scopedDir := filepath.Join(root, "@anthropic-ai")
	orphanOld := filepath.Join(scopedDir, ".claude-code-RGUjEX2p")
	orphanNew := filepath.Join(scopedDir, ".claude-code-NEW12345")
	orphanNoSibling := filepath.Join(scopedDir, ".mystery-ABCD1234")
	normalPkg := filepath.Join(scopedDir, "claude-code")
	dotBin := filepath.Join(root, ".bin")

	for _, d := range []string{orphanOld, orphanNew, orphanNoSibling, normalPkg, dotBin} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	if err := os.WriteFile(filepath.Join(orphanOld, "a.bin"), make([]byte, 512), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(orphanNew, "b.bin"), make([]byte, 256), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(orphanNoSibling, "c.bin"), make([]byte, 999), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(normalPkg, "index.js"), make([]byte, 1024), 0o644); err != nil {
		t.Fatal(err)
	}

	past := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(filepath.Join(orphanOld, "a.bin"), past, past)
	_ = os.Chtimes(orphanOld, past, past)
	_ = os.Chtimes(filepath.Join(orphanNoSibling, "c.bin"), past, past)
	_ = os.Chtimes(orphanNoSibling, past, past)

	r := Rule{
		ID:               "npm-orphaned-temp",
		Name:             "Orphaned npm staging folders",
		Tier:             TierSafe,
		Scope:            "npm_orphan",
		Patterns:         []string{root},
		NameRegex:        `^\.[a-zA-Z0-9][a-zA-Z0-9._-]*-[A-Za-z0-9]{8}$`,
		RequireSibling:   true,
		MatchType:        "dir",
		MinAgeHours:      24,
		Action:           ActionRemoveDir,
		EnabledByDefault: true,
	}

	findings, err := Evaluate(context.Background(), []Rule{r}, MatchOptions{
		Now:          time.Now(),
		RunningProcs: map[string]bool{},
	})
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("expected 1 finding, got %d", len(findings))
	}
	f := findings[0]
	if len(f.Targets) != 2 {
		t.Fatalf("expected 2 orphan candidates (1 eligible, 1 too new), got %d: %+v", len(f.Targets), f.Targets)
	}
	if f.ReclaimBytes != 512 {
		t.Fatalf("expected 512 reclaimable bytes, got %d", f.ReclaimBytes)
	}
	if f.SkippedBytes != 256 {
		t.Fatalf("expected 256 skipped bytes, got %d", f.SkippedBytes)
	}
}
