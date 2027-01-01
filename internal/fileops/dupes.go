package fileops

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"sort"
	"sync"

	"cleanwin/internal/scanner"
)

const partialChunkSize = 4 * 1024

// DupeGroup represents a set of byte-identical files.
type DupeGroup struct {
	Hash        string   `json:"sha256"`
	Size        uint64   `json:"size_bytes"`
	WastedBytes uint64   `json:"wasted_bytes"`
	Paths       []string `json:"paths"`
}

// DupeReport aggregates all detected duplicate file groups.
type DupeReport struct {
	Root              string      `json:"root"`
	MinSize           uint64      `json:"min_size_bytes"`
	TotalGroups       int         `json:"total_groups"`
	TotalWastedBytes  uint64      `json:"total_wasted_bytes"`
	SizeCandidates    int         `json:"size_candidates"`
	PartialCandidates int         `json:"partial_candidates"`
	ElapsedMs         int64       `json:"elapsed_ms"`
	Groups            []DupeGroup `json:"groups"`
}

// FindDupes runs a 3-stage duplicate scan (exact size -> 4KB head+tail hash -> full SHA-256).
// Never modifies or deletes any files.
func FindDupes(ctx context.Context, tree *scanner.Tree, minSize uint64, limit int, workers int) (DupeReport, error) {
	if minSize == 0 {
		minSize = 1024 * 1024 // Default 1 MB to keep scans crisp and high-signal.
	}
	if workers <= 0 {
		workers = 8
	}

	// Stage 1: Group by exact file size (zero disk I/O).
	bySize := make(map[uint64][]string, 1024)
	for i := 1; i < len(tree.Nodes); i++ {
		n := tree.Nodes[i]
		if n.IsDir() || n.IsReparse() || n.IsCloudPlaceholder() || n.Size < minSize {
			continue
		}
		bySize[n.Size] = append(bySize[n.Size], tree.Path(uint32(i)))
	}

	var stage1 []hashJob
	for sz, paths := range bySize {
		if len(paths) < 2 {
			continue
		}
		for _, p := range paths {
			stage1 = append(stage1, hashJob{size: sz, path: p})
		}
	}

	// Stage 2: Partial head+tail SHA-256 (eliminates almost all non-identical size collisions).
	type partialKey struct {
		size uint64
		hash string
	}
	partialResults := hashCandidates(ctx, stage1, workers, true)
	byPartial := make(map[partialKey][]string, len(partialResults))
	for _, r := range partialResults {
		if r.hash == "" {
			continue
		}
		k := partialKey{size: r.size, hash: r.hash}
		byPartial[k] = append(byPartial[k], r.path)
	}

	var stage2 []hashJob
	for k, paths := range byPartial {
		if len(paths) < 2 {
			continue
		}
		for _, p := range paths {
			stage2 = append(stage2, hashJob{size: k.size, path: p})
		}
	}

	// Stage 3: Full streaming SHA-256 on surviving candidates only.
	fullResults := hashCandidates(ctx, stage2, workers, false)
	byFull := make(map[partialKey][]string, len(fullResults))
	for _, r := range fullResults {
		if r.hash == "" {
			continue
		}
		k := partialKey{size: r.size, hash: r.hash}
		byFull[k] = append(byFull[k], r.path)
	}

	var groups []DupeGroup
	var totalWasted uint64
	for k, paths := range byFull {
		if len(paths) < 2 {
			continue
		}
		sort.Strings(paths)
		wasted := k.size * uint64(len(paths)-1)
		totalWasted += wasted
		groups = append(groups, DupeGroup{
			Hash:        k.hash,
			Size:        k.size,
			WastedBytes: wasted,
			Paths:       paths,
		})
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].WastedBytes != groups[j].WastedBytes {
			return groups[i].WastedBytes > groups[j].WastedBytes
		}
		return groups[i].Size > groups[j].Size
	})

	totalGroups := len(groups)
	if limit > 0 && len(groups) > limit {
		groups = groups[:limit]
	}

	return DupeReport{
		Root:              tree.Root,
		MinSize:           minSize,
		TotalGroups:       totalGroups,
		TotalWastedBytes:  totalWasted,
		SizeCandidates:    len(stage1),
		PartialCandidates: len(stage2),
		Groups:            groups,
	}, ctx.Err()
}

type hashJob struct {
	size uint64
	path string
}

type hashResult struct {
	size uint64
	path string
	hash string
}

var copyBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 1024*1024) // 1 MB reusable buffer
		return &b
	},
}

func hashCandidates(ctx context.Context, items []hashJob, workers int, partial bool) []hashResult {
	if len(items) == 0 {
		return nil
	}
	jobs := make(chan hashJob, len(items))
	results := make([]hashResult, len(items))
	for _, it := range items {
		jobs <- it
	}
	close(jobs)

	var (
		mu  sync.Mutex
		idx int
		wg  sync.WaitGroup
	)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				if ctx.Err() != nil {
					return
				}
				var h string
				var err error
				if partial {
					h, err = hashPartialFile(j.path, j.size)
				} else {
					h, err = hashFullFile(j.path)
				}
				if err != nil {
					continue
				}
				mu.Lock()
				results[idx] = hashResult{size: j.size, path: j.path, hash: h}
				idx++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return results[:idx]
}

func hashPartialFile(path string, size uint64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	var buf [partialChunkSize]byte
	n, err := io.ReadFull(f, buf[:])
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return "", err
	}
	h.Write(buf[:n])

	if size > partialChunkSize*2 {
		if _, err := f.Seek(int64(size)-partialChunkSize, io.SeekStart); err != nil {
			return "", err
		}
		n2, err := io.ReadFull(f, buf[:])
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return "", err
		}
		h.Write(buf[:n2])
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func hashFullFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	bp := copyBufPool.Get().(*[]byte)
	defer copyBufPool.Put(bp)
	if _, err := io.CopyBuffer(h, f, *bp); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
