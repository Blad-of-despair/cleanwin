//go:build windows

package fileops

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"cleanwin/internal/scanner"
)

func TestFindProjectBloatDetectsStaleNodeModules(t *testing.T) {
	root := t.TempDir()
	proj := filepath.Join(root, "my-app")
	nm := filepath.Join(proj, "node_modules")
	if err := os.MkdirAll(nm, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "package.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nm, "lib.js"), make([]byte, 4096), 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-30 * 24 * time.Hour)
	_ = os.Chtimes(nm, past, past)

	sc := &scanner.WalkScanner{}
	tree, err := sc.Scan(context.Background(), root, scanner.ScanOptions{Workers: 2}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rep := FindProjectBloat(tree, 14, time.Now())
	if len(rep.Artifacts) != 1 || rep.Artifacts[0].Kind != "node_modules" || !rep.Artifacts[0].Stale {
		t.Fatalf("expected 1 stale node_modules artifact, got %+v", rep)
	}
}

func TestFindTidyItemsFindsEmptyDir(t *testing.T) {
	root := t.TempDir()
	empty := filepath.Join(root, "empty-folder")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	sc := &scanner.WalkScanner{}
	tree, err := sc.Scan(context.Background(), root, scanner.ScanOptions{Workers: 2}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rep := FindTidyItems(tree, 50)
	if len(rep.EmptyDirs) != 1 || filepath.Base(rep.EmptyDirs[0]) != "empty-folder" {
		t.Fatalf("expected empty-folder, got %+v", rep)
	}
}
