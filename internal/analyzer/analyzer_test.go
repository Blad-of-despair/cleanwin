package analyzer

import (
	"testing"

	"cleanwin/internal/scanner"
)

func TestAnalyzeTopDirsFilesAndExtensions(t *testing.T) {
	tree := &scanner.Tree{
		Root: `C:\test`,
		Nodes: []scanner.Node{
			{Parent: scanner.NoParent, Name: `C:\test`, Flags: scanner.FlagDir},
			{Parent: 0, Name: "big", Flags: scanner.FlagDir},
			{Parent: 0, Name: "small", Flags: scanner.FlagDir},
			{Parent: 1, Name: "a.bin", Size: 800},
			{Parent: 1, Name: "b.log", Size: 100},
			{Parent: 2, Name: "c.log", Size: 100},
		},
		Stats: scanner.ScanStats{Files: 3, Dirs: 2, TotalBytes: 1000},
	}
	tree.Rollup()

	b := Analyze(tree, 5)
	if len(b.TopDirs) != 2 || b.TopDirs[0].Size != 900 {
		t.Fatalf("unexpected top dirs: %+v", b.TopDirs)
	}
	if len(b.LargestFiles) != 3 || b.LargestFiles[0].Size != 800 {
		t.Fatalf("unexpected largest files: %+v", b.LargestFiles)
	}
	if len(b.TopExts) != 2 || b.TopExts[0].Extension != ".bin" || b.TopExts[1].FileCount != 2 {
		t.Fatalf("unexpected extensions: %+v", b.TopExts)
	}
}
