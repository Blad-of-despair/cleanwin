//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSearchSmartEntriesAndLiveDir(t *testing.T) {
	idx := &smartIndex{
		root:  `C:\`,
		scope: "personal",
		entries: []smartEntry{
			{path: `C:\Users\me\Documents\report-2027.pdf`, name: "report-2027.pdf", lowerName: "report-2027.pdf", ext: ".pdf", size: 2048},
			{path: `C:\Users\me\Downloads\photo.png`, name: "photo.png", lowerName: "photo.png", ext: ".png", size: 4096},
		},
	}

	hits, total := searchSmartEntries(idx, "report 2027", ".pdf", "file", "")
	if total != 1 || len(hits) != 1 || hits[0].Name != "report-2027.pdf" {
		t.Fatalf("unexpected smart search hits: total=%d hits=%+v", total, hits)
	}
	scoped, scopedTotal := searchSmartEntries(idx, "report", ".pdf", "file", `C:\Users\me\Downloads`)
	if scopedTotal != 0 || len(scoped) != 0 {
		t.Fatalf("expected 0 scoped hits outside Downloads, got total=%d hits=%+v", scopedTotal, scoped)
	}
	miss, missTotal := searchSmartEntries(idx, "nonexistent", "", "", "")
	if missTotal != 0 || len(miss) != 0 {
		t.Fatalf("expected 0 hits, got total=%d hits=%+v", missTotal, miss)
	}

	dir := t.TempDir()
	newFile := filepath.Join(dir, "fresh-invoice-2027.txt")
	if err := os.WriteFile(newFile, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	live := searchLiveDir(dir, "fresh invoice", "", "file")
	if len(live) != 1 || live[0].Name != "fresh-invoice-2027.txt" {
		t.Fatalf("expected live dir hit, got %+v", live)
	}
}
