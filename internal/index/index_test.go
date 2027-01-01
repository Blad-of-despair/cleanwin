package index

import (
	"path/filepath"
	"testing"

	"cleanwin/internal/scanner"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	tree := &scanner.Tree{
		Root:    `C:\`,
		Backend: "parallel-win32",
		Nodes: []scanner.Node{
			{Parent: scanner.NoParent, Name: `C:\`, Flags: scanner.FlagDir},
			{Parent: 0, Name: "Users", Flags: scanner.FlagDir},
			{Parent: 1, Name: "hello.txt", Size: 1234, ModTime: 99999999},
		},
		Stats: scanner.ScanStats{Files: 1, Dirs: 1, TotalBytes: 1234},
	}
	tree.Rollup()

	p := filepath.Join(t.TempDir(), "c.cwi")
	if err := Save(p, tree); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	meta, err := ReadMeta(p)
	if err != nil {
		t.Fatalf("ReadMeta failed: %v", err)
	}
	if meta.NodeCount != 3 || meta.Bytes != 1234 || meta.Root != `C:\` {
		t.Fatalf("unexpected meta: %+v", meta)
	}
	loaded, _, err := Load(p)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if len(loaded.Nodes) != 3 || loaded.Nodes[0].TotalSize != 1234 || loaded.Nodes[2].Name != "hello.txt" {
		t.Fatalf("unexpected loaded tree: %+v", loaded.Nodes)
	}
}
