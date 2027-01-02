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

func TestSearchMultiTermAndFilters(t *testing.T) {
	tree := &scanner.Tree{
		Root: `C:\`,
		Nodes: []scanner.Node{
			{Parent: scanner.NoParent, Name: `C:\`, Flags: scanner.FlagDir},
			{Parent: 0, Name: "Projects", Flags: scanner.FlagDir},
			{Parent: 1, Name: "report-final-2027.pdf", Size: 2048},
			{Parent: 1, Name: "report-draft.txt", Size: 512},
			{Parent: 1, Name: "photo-vacation.png", Size: 4096},
		},
	}
	tree.Rollup()

	res := Search(tree, SearchOptions{Query: "report 2027", Extension: "pdf", MinSize: 1024})
	if res.TotalMatches != 1 || res.Hits[0].Name != "report-final-2027.pdf" {
		t.Fatalf("unexpected search result: %+v", res)
	}

	empty := Search(tree, SearchOptions{Query: "does-not-exist-anywhere"})
	if empty.TotalMatches != 0 || empty.Hits == nil || len(empty.Hits) != 0 {
		t.Fatalf("expected non-nil empty slice for zero matches, got %#v", empty)
	}
}

func TestCategorizeConservesExactBytes(t *testing.T) {
	tree := &scanner.Tree{
		Root: `C:\`,
		Nodes: []scanner.Node{
			{Parent: scanner.NoParent, Name: `C:\`, Flags: scanner.FlagDir},
			{Parent: 0, Name: "Windows", Flags: scanner.FlagDir},
			{Parent: 1, Name: "a.dll", Size: 1000},
			{Parent: 0, Name: "Users", Flags: scanner.FlagDir},
			{Parent: 3, Name: "me", Flags: scanner.FlagDir},
			{Parent: 4, Name: ".ollama", Flags: scanner.FlagDir},
			{Parent: 5, Name: "models", Flags: scanner.FlagDir},
			{Parent: 6, Name: "weights", Size: 5000},
			{Parent: 4, Name: "video.mp4", Size: 2000},
			{Parent: 4, Name: "notes.md", Size: 500},
		},
	}
	tree.Rollup()

	rep := Categorize(tree)
	var sum uint64
	for _, c := range rep.Categories {
		sum += c.Size
	}
	if sum != 8500 || rep.TotalBytes != 8500 {
		t.Fatalf("expected conserved total 8500, got sum=%d total=%d (%+v)", sum, rep.TotalBytes, rep.Categories)
	}
}

func TestFindDupesExactMatchOnly(t *testing.T) {
	root := t.TempDir()
	same := make([]byte, 20000)
	for i := range same {
		same[i] = byte(i % 251)
	}
	diffMid := make([]byte, 20000)
	copy(diffMid, same)
	diffMid[10000] ^= 0xFF // Same size, same head/tail, different middle!

	if err := os.WriteFile(filepath.Join(root, "a.bin"), same, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b.bin"), same, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "c.bin"), diffMid, 0o644); err != nil {
		t.Fatal(err)
	}

	sc := &scanner.WalkScanner{}
	tree, err := sc.Scan(context.Background(), root, scanner.ScanOptions{Workers: 2}, nil)
	if err != nil {
		t.Fatal(err)
	}

	rep, err := FindDupes(context.Background(), tree, 1024, 10, 4)
	if err != nil {
		t.Fatal(err)
	}
	if rep.TotalGroups != 1 || len(rep.Groups[0].Paths) != 2 || rep.TotalWastedBytes != 20000 {
		t.Fatalf("expected 1 dupe group of 2 files wasting 20000, got %+v", rep)
	}
}

func TestTransferCopyVerifyAndConflicts(t *testing.T) {
	src := t.TempDir()
	dst := filepath.Join(t.TempDir(), "out")
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	payload := []byte("hello parallel win32 copy engine")
	srcFile := filepath.Join(src, "sub", "hello.txt")
	if err := os.WriteFile(srcFile, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-24 * time.Hour).Truncate(time.Second)
	_ = os.Chtimes(srcFile, past, past)

	rep, err := Transfer(context.Background(), src, dst, TransferOptions{
		Workers:      4,
		Conflict:     ConflictSkip,
		Verify:       true,
		PreserveTime: true,
	})
	if err != nil {
		t.Fatalf("Transfer copy failed: %v", err)
	}
	if rep.FilesCopied != 1 || rep.FilesFailed != 0 || rep.BytesCopied != uint64(len(payload)) {
		t.Fatalf("unexpected transfer report: %+v", rep)
	}

	// Second run with ConflictSkip should skip cleanly.
	rep2, err := Transfer(context.Background(), src, dst, TransferOptions{
		Workers:  4,
		Conflict: ConflictSkip,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rep2.FilesSkipped != 1 || rep2.FilesCopied != 0 {
		t.Fatalf("expected 1 skipped on conflict, got %+v", rep2)
	}

	// Prevent self-nesting copy.
	if _, err := Transfer(context.Background(), src, filepath.Join(src, "nested"), TransferOptions{}); err == nil {
		t.Fatalf("expected self-nesting error")
	}

	// Instant same-volume move.
	moved := filepath.Join(t.TempDir(), "moved")
	repMv, err := Transfer(context.Background(), dst, moved, TransferOptions{Move: true})
	if err != nil {
		t.Fatalf("Move failed: %v", err)
	}
	if repMv.Mode != "move-instant" {
		t.Fatalf("expected move-instant on same volume, got %s", repMv.Mode)
	}
	if _, err := os.Stat(filepath.Join(moved, "sub", "hello.txt")); err != nil {
		t.Fatalf("moved file missing: %v", err)
	}
}

func TestRobocopyExitCodesAndBackend(t *testing.T) {
	for _, okCode := range []int{0, 1, 2, 3, 7} {
		if !isRobocopySuccess(okCode) {
			t.Fatalf("expected robocopy code %d to be treated as success", okCode)
		}
	}
	for _, badCode := range []int{-1, 8, 9, 16} {
		if isRobocopySuccess(badCode) {
			t.Fatalf("expected robocopy code %d to be treated as failure", badCode)
		}
	}

	src := t.TempDir()
	dst := filepath.Join(t.TempDir(), "robo-out")
	if err := os.WriteFile(filepath.Join(src, "sample.txt"), []byte("robocopy backend test"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := Transfer(context.Background(), src, dst, TransferOptions{
		Engine:   "robocopy",
		Workers:  4,
		Conflict: ConflictSkip,
	})
	if err != nil {
		t.Fatalf("robocopy transfer failed: %v", err)
	}
	if rep.Mode != "robocopy-copy" || rep.FilesCopied != 1 {
		t.Fatalf("unexpected robocopy report: %+v", rep)
	}
	if _, err := os.Stat(filepath.Join(dst, "sample.txt")); err != nil {
		t.Fatalf("copied file missing: %v", err)
	}
}
