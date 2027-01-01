package scanner

import (
	"context"
	"path/filepath"
	"strings"
	"time"
)

const NoParent uint32 = ^uint32(0)

// Node flags stored as a compact bitmask per entry.
const (
	FlagDir uint8 = 1 << iota
	FlagReparse
	FlagCloudPlaceholder
	FlagAccessDenied
)

// Node is a compact flat-array representation of a file or directory.
type Node struct {
	Parent    uint32
	Name      string
	Size      uint64 // Direct on-disk bytes for files; 0 for dirs before rollup.
	TotalSize uint64 // Recursive bytes including children (computed bottom-up).
	FileCount uint64 // Recursive file count.
	DirCount  uint64 // Recursive subdirectory count.
	ModTime   int64  // Unix nanoseconds.
	Flags     uint8
}

func (n Node) IsDir() bool              { return n.Flags&FlagDir != 0 }
func (n Node) IsReparse() bool          { return n.Flags&FlagReparse != 0 }
func (n Node) IsCloudPlaceholder() bool { return n.Flags&FlagCloudPlaceholder != 0 }
func (n Node) IsAccessDenied() bool     { return n.Flags&FlagAccessDenied != 0 }

// Tree stores scanned filesystem entries in a flat, parent-indexed slice.
type Tree struct {
	Root        string
	Backend     string
	Duration    time.Duration
	Nodes       []Node
	Stats       ScanStats
	DeniedPaths []string
}

// Path reconstructs the full path of node idx by walking parent links.
func (t *Tree) Path(idx uint32) string {
	if int(idx) >= len(t.Nodes) {
		return ""
	}
	if idx == 0 {
		return t.Root
	}
	var parts []string
	cur := idx
	for cur != NoParent && cur != 0 {
		parts = append(parts, t.Nodes[cur].Name)
		cur = t.Nodes[cur].Parent
	}
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return filepath.Join(append([]string{t.Root}, parts...)...)
}

// Children returns the indices of immediate children of parentIdx.
func (t *Tree) Children(parentIdx uint32) []uint32 {
	var out []uint32
	for i := int(parentIdx) + 1; i < len(t.Nodes); i++ {
		if t.Nodes[i].Parent == parentIdx {
			out = append(out, uint32(i))
		}
	}
	return out
}

// Rollup computes recursive TotalSize, FileCount, and DirCount bottom-up.
// Requires parent index < child index for all nodes (guaranteed by BFS/queue walk).
func (t *Tree) Rollup() {
	for i := len(t.Nodes) - 1; i >= 0; i-- {
		n := &t.Nodes[i]
		if !n.IsDir() {
			n.TotalSize = n.Size
			n.FileCount = 1
		}
		if n.Parent != NoParent && int(n.Parent) < i {
			p := &t.Nodes[n.Parent]
			p.TotalSize += n.TotalSize
			p.FileCount += n.FileCount
			if n.IsDir() {
				p.DirCount += n.DirCount + 1
			}
		}
	}
}

// ScanStats captures live and final metrics for a scan.
type ScanStats struct {
	Files      uint64
	Dirs       uint64
	TotalBytes uint64
	DeniedDirs uint64
	Reparse    uint64
	CloudFiles uint64
	Elapsed    time.Duration
}

// ScanOptions configures traversal limits and concurrency.
type ScanOptions struct {
	Workers         int
	MaxDepth        int // 0 = unlimited
	ProgressEvery   time.Duration
	SkipSystemRoots bool
}

// Scanner is implemented by every scanning backend (parallel Win32 walk, raw NTFS MFT).
type Scanner interface {
	Name() string
	Scan(ctx context.Context, root string, opts ScanOptions, onProgress func(ScanStats)) (*Tree, error)
}

// New selects the best scanner backend for the requested mode ("auto", "walk", "mft").
func New(backend string, root string) (Scanner, error) {
	mode := strings.ToLower(strings.TrimSpace(backend))
	if mode == "" || mode == "auto" {
		if IsMFTAvailable(root) {
			return &MFTScanner{}, nil
		}
		return &WalkScanner{}, nil
	}
	switch mode {
	case "walk":
		return &WalkScanner{}, nil
	case "mft":
		return &MFTScanner{}, nil
	default:
		return nil, &UnsupportedBackendError{Backend: backend}
	}
}

// UnsupportedBackendError is returned for unknown --backend flag values.
type UnsupportedBackendError struct {
	Backend string
}

func (e *UnsupportedBackendError) Error() string {
	return "unsupported scanner backend: " + e.Backend + " (expected auto, walk, or mft)"
}

// DirSummary holds lightweight aggregate statistics without retaining every file node.
type DirSummary struct {
	TotalBytes   uint64
	FileCount    uint64
	DirCount     uint64
	NewestMod    time.Time
	OldestMod    time.Time
	DeniedDirs   uint64
	SkippedFiles uint64
	SkippedBytes uint64
	CloudFiles   uint64
}
