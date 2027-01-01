//go:build windows

package scanner

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWalkScannerTotalsAndRollup(t *testing.T) {
	root := t.TempDir()
	mustMkdir(t, filepath.Join(root, "a", "sub"))
	mustMkdir(t, filepath.Join(root, "b"))
	mustWriteBytes(t, filepath.Join(root, "root.bin"), 100)
	mustWriteBytes(t, filepath.Join(root, "a", "one.bin"), 250)
	mustWriteBytes(t, filepath.Join(root, "a", "sub", "two.bin"), 650)
	mustWriteBytes(t, filepath.Join(root, "b", "three.bin"), 500)

	s := &WalkScanner{}
	tree, err := s.Scan(context.Background(), root, ScanOptions{Workers: 4}, nil)
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}
	if tree.Nodes[0].TotalSize != 1500 {
		t.Fatalf("expected total size 1500, got %d", tree.Nodes[0].TotalSize)
	}
	if tree.Stats.Files != 4 {
		t.Fatalf("expected 4 files, got %d", tree.Stats.Files)
	}
	if tree.Stats.Dirs != 3 {
		t.Fatalf("expected 3 subdirs, got %d", tree.Stats.Dirs)
	}
}

func TestMeasureDirRespectsCutoff(t *testing.T) {
	root := t.TempDir()
	oldFile := filepath.Join(root, "old.tmp")
	newFile := filepath.Join(root, "new.tmp")
	mustWriteBytes(t, oldFile, 400)
	mustWriteBytes(t, newFile, 600)

	past := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(oldFile, past, past); err != nil {
		t.Fatalf("chtimes failed: %v", err)
	}

	cutoff := time.Now().Add(-24 * time.Hour)
	summary, err := MeasureDir(context.Background(), root, cutoff)
	if err != nil {
		t.Fatalf("MeasureDir failed: %v", err)
	}
	if summary.TotalBytes != 400 {
		t.Fatalf("expected eligible 400 bytes, got %d", summary.TotalBytes)
	}
	if summary.SkippedBytes != 600 || summary.SkippedFiles != 1 {
		t.Fatalf("expected 1 skipped file (600 bytes), got %d (%d bytes)", summary.SkippedFiles, summary.SkippedBytes)
	}
}

func mustMkdir(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", p, err)
	}
}

func mustWriteBytes(t *testing.T, p string, n int) {
	t.Helper()
	if err := os.WriteFile(p, make([]byte, n), 0o644); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
}
