package analyzer

import (
	"path/filepath"
	"sort"
	"strings"

	"cleanwin/internal/scanner"
)

// Entry summarizes a single directory or file entry in a disk breakdown.
type Entry struct {
	Path      string  `json:"path"`
	Size      uint64  `json:"size_bytes"`
	SharePct  float64 `json:"share_pct"`
	FileCount uint64  `json:"file_count,omitempty"`
}

// ExtSummary summarizes disk usage for a single file extension.
type ExtSummary struct {
	Extension string  `json:"extension"`
	Size      uint64  `json:"size_bytes"`
	FileCount uint64  `json:"file_count"`
	SharePct  float64 `json:"share_pct"`
}

// Breakdown holds the top-level analytics computed from a scanned Tree.
type Breakdown struct {
	Root         string       `json:"root"`
	TotalBytes   uint64       `json:"total_bytes"`
	TotalFiles   uint64       `json:"total_files"`
	TotalDirs    uint64       `json:"total_dirs"`
	TopDirs      []Entry      `json:"top_dirs"`
	LargestFiles []Entry      `json:"largest_files"`
	TopExts      []ExtSummary `json:"top_extensions"`
}

// Analyze extracts top immediate directories, largest files, and top extensions from tree.
func Analyze(tree *scanner.Tree, limit int) Breakdown {
	if limit <= 0 {
		limit = 10
	}
	b := Breakdown{
		Root:       tree.Root,
		TotalBytes: tree.Nodes[0].TotalSize,
		TotalFiles: tree.Stats.Files,
		TotalDirs:  tree.Stats.Dirs,
	}
	denom := float64(b.TotalBytes)
	if denom <= 0 {
		denom = 1
	}

	// Top immediate child directories of root.
	var topDirs []Entry
	for _, cid := range tree.Children(0) {
		n := tree.Nodes[cid]
		if !n.IsDir() || n.TotalSize == 0 {
			continue
		}
		topDirs = append(topDirs, Entry{
			Path:      tree.Path(cid),
			Size:      n.TotalSize,
			SharePct:  float64(n.TotalSize) * 100 / denom,
			FileCount: n.FileCount,
		})
	}
	sort.Slice(topDirs, func(i, j int) bool { return topDirs[i].Size > topDirs[j].Size })
	if len(topDirs) > limit {
		topDirs = topDirs[:limit]
	}
	b.TopDirs = topDirs

	// Largest files + extension totals in one linear pass.
	type fileRef struct {
		idx  uint32
		size uint64
	}
	extMap := make(map[string]*ExtSummary, 64)
	var largest []fileRef

	for i := 1; i < len(tree.Nodes); i++ {
		n := tree.Nodes[i]
		if n.IsDir() || n.Size == 0 {
			continue
		}
		ext := strings.ToLower(filepath.Ext(n.Name))
		if ext == "" {
			ext = "(none)"
		}
		es := extMap[ext]
		if es == nil {
			es = &ExtSummary{Extension: ext}
			extMap[ext] = es
		}
		es.Size += n.Size
		es.FileCount++

		if len(largest) < limit {
			largest = append(largest, fileRef{idx: uint32(i), size: n.Size})
			sort.Slice(largest, func(a, b int) bool { return largest[a].size > largest[b].size })
		} else if n.Size > largest[len(largest)-1].size {
			largest[len(largest)-1] = fileRef{idx: uint32(i), size: n.Size}
			sort.Slice(largest, func(a, b int) bool { return largest[a].size > largest[b].size })
		}
	}

	b.LargestFiles = make([]Entry, len(largest))
	for i, fr := range largest {
		b.LargestFiles[i] = Entry{
			Path:     tree.Path(fr.idx),
			Size:     fr.size,
			SharePct: float64(fr.size) * 100 / denom,
		}
	}

	exts := make([]ExtSummary, 0, len(extMap))
	for _, es := range extMap {
		es.SharePct = float64(es.Size) * 100 / denom
		exts = append(exts, *es)
	}
	sort.Slice(exts, func(i, j int) bool { return exts[i].Size > exts[j].Size })
	if len(exts) > limit {
		exts = exts[:limit]
	}
	b.TopExts = exts

	return b
}
