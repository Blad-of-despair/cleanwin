//go:build windows

package cleaner

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"cleanwin/internal/rules"
)

func TestExecuteDryRunDoesNotDelete(t *testing.T) {
	root := t.TempDir()
	f := filepath.Join(root, "cache.tmp")
	if err := os.WriteFile(f, make([]byte, 1024), 0o644); err != nil {
		t.Fatal(err)
	}
	findings := []rules.Finding{{
		Rule: rules.Rule{
			ID:     "test-rule",
			Tier:   rules.TierSafe,
			Action: rules.ActionRemoveContents,
		},
		Targets: []rules.MatchTarget{{
			Path:         root,
			AllowedRoot:  root,
			ReclaimBytes: 1024,
			FileCount:    1,
		}},
		ReclaimBytes: 1024,
	}}

	sum, err := Execute(context.Background(), findings, Options{Apply: false})
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	if !sum.DryRun || sum.DeletedBytes != 1024 {
		t.Fatalf("unexpected dry-run summary: %+v", sum)
	}
	if _, err := os.Stat(f); err != nil {
		t.Fatalf("dry-run deleted file: %v", err)
	}
}

func TestExecuteApplyRespectsMinAgeAndWritesAuditLog(t *testing.T) {
	root := t.TempDir()
	logDir := t.TempDir()
	oldFile := filepath.Join(root, "old.tmp")
	newFile := filepath.Join(root, "new.tmp")
	if err := os.WriteFile(oldFile, make([]byte, 512), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newFile, make([]byte, 256), 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(oldFile, past, past)

	findings := []rules.Finding{{
		Rule: rules.Rule{
			ID:          "user-temp",
			Tier:        rules.TierSafe,
			Action:      rules.ActionRemoveContents,
			MinAgeHours: 24,
		},
		Targets: []rules.MatchTarget{{
			Path:         root,
			AllowedRoot:  root,
			ReclaimBytes: 512,
			FileCount:    2,
		}},
	}}

	sum, err := Execute(context.Background(), findings, Options{
		Apply:       true,
		AuditLogDir: logDir,
	})
	if err != nil {
		t.Fatalf("Execute apply failed: %v", err)
	}
	if sum.DeletedBytes != 512 || sum.SkippedBytes != 256 {
		t.Fatalf("expected 512 deleted / 256 skipped, got %d / %d", sum.DeletedBytes, sum.SkippedBytes)
	}
	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Fatalf("old file should have been removed")
	}
	if _, err := os.Stat(newFile); err != nil {
		t.Fatalf("new file should have been preserved: %v", err)
	}
	if sum.AuditLogPath == "" {
		t.Fatalf("expected audit log path")
	}
	if _, err := os.Stat(sum.AuditLogPath); err != nil {
		t.Fatalf("audit log missing: %v", err)
	}
}

func TestVerifyTargetSafetyBlocksEscape(t *testing.T) {
	root := t.TempDir()
	other := t.TempDir()
	if err := verifyTargetSafety(other, root); err == nil {
		t.Fatalf("expected escape error for %s outside %s", other, root)
	}
}

func TestIsProtectedPathBlocksSystemAndUserRoots(t *testing.T) {
	cases := []string{
		`C:\`,
		`C:\Windows`,
		`C:\Windows\System32`,
		`C:\Windows\System32\drivers`,
		`C:\Windows\Installer`,
		`C:\Program Files`,
		`C:\Program Files (x86)`,
	}
	if up := os.Getenv("USERPROFILE"); up != "" {
		cases = append(cases,
			up,
			filepath.Join(up, "Documents"),
			filepath.Join(up, "Documents", "MyProject"),
			filepath.Join(up, "Desktop"),
			filepath.Join(up, "Downloads"),
		)
	}
	for _, p := range cases {
		if blocked, reason := IsProtectedPath(p); !blocked {
			t.Errorf("expected %q to be protected, but it was allowed", p)
		} else if reason == "" {
			t.Errorf("expected non-empty reason for protected path %q", p)
		}
	}

	// Explicitly scoped temp/cache subdirectories should remain cleanable.
	allowed := []string{}
	if la := os.Getenv("LOCALAPPDATA"); la != "" {
		allowed = append(allowed, filepath.Join(la, "Temp"), filepath.Join(la, "npm-cache"))
	}
	allowed = append(allowed, `C:\Program Files\nodejs\node_modules\@scope\.pkg-12345678`)
	for _, p := range allowed {
		if blocked, reason := IsProtectedPath(p); blocked {
			t.Errorf("expected %q to be allowed, got blocked: %s", p, reason)
		}
	}
}

func TestIsInteractiveProtectedPathAllowsPersonalFiles(t *testing.T) {
	up := os.Getenv("USERPROFILE")
	if up == "" {
		t.Skip("USERPROFILE not set")
	}
	// Exact personal folder roots and system paths remain blocked.
	mustBlock := []string{
		`C:\`,
		`E:\`,
		`C:\Windows\System32`,
		filepath.Join(up, "Downloads"),
		filepath.Join(up, "Documents"),
		filepath.Join(up, "Desktop"),
	}
	for _, p := range mustBlock {
		if blocked, _ := IsInteractiveProtectedPath(p); !blocked {
			t.Errorf("expected interactive mode to block %q", p)
		}
	}
	// Individual files/subfolders inside personal folders must be allowed for explicit user Delete/Rename/Save.
	mustAllow := []string{
		filepath.Join(up, "Downloads", "sample.zip"),
		filepath.Join(up, "Documents", "Notes", "draft.md"),
		filepath.Join(up, "Desktop", "temp.txt"),
		filepath.Join(up, "Pictures", "photo.jpg"),
	}
	for _, p := range mustAllow {
		if blocked, reason := IsInteractiveProtectedPath(p); blocked {
			t.Errorf("expected interactive mode to allow %q, got blocked: %s", p, reason)
		}
	}
}
