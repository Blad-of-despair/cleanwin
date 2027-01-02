package fileops

import (
	"path/filepath"
	"sort"
	"strings"

	"cleanwin/internal/scanner"
)

// SearchOptions filters nodes during an in-memory tree search.
type SearchOptions struct {
	Query      string
	Extension  string // e.g. ".pdf" or "pdf"
	MinSize    uint64
	MaxSize    uint64
	TypeFilter string // "", "file", or "dir"
	Limit      int
	MatchPath  bool   // Match against full path instead of filename only
	ScopeDir   string // Optional folder prefix filter (e.g. D:\Photos)
}

// SearchHit represents one matching file or directory.
type SearchHit struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	IsDir     bool   `json:"is_dir"`
	Size      uint64 `json:"size_bytes"`
	ModTimeNs int64  `json:"mod_time_ns,omitempty"`
}

// SearchResult bundles search matches and scan metadata.
type SearchResult struct {
	Root         string      `json:"root"`
	Query        string      `json:"query"`
	TotalMatches int         `json:"total_matches"`
	SearchMs     float64     `json:"search_ms"`
	Hits         []SearchHit `json:"hits"`
}

// Search performs a fast linear scan over tree.Nodes matching all whitespace-separated query terms.
func Search(tree *scanner.Tree, opts SearchOptions) SearchResult {
	terms := strings.Fields(strings.ToLower(strings.TrimSpace(opts.Query)))
	extFilter := strings.ToLower(strings.TrimSpace(opts.Extension))
	if extFilter != "" && !strings.HasPrefix(extFilter, ".") {
		extFilter = "." + extFilter
	}
	typeFilter := strings.ToLower(strings.TrimSpace(opts.TypeFilter))
	scopePrefix := ""
	if strings.TrimSpace(opts.ScopeDir) != "" {
		sp := strings.ToLower(filepath.Clean(opts.ScopeDir))
		if !strings.HasSuffix(sp, `\`) {
			sp += `\`
		}
		scopePrefix = sp
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = 50
	}

	hits := make([]SearchHit, 0)
	total := 0

	for i := 1; i < len(tree.Nodes); i++ {
		n := tree.Nodes[i]
		isDir := n.IsDir()

		if typeFilter == "file" && isDir {
			continue
		}
		if typeFilter == "dir" && !isDir {
			continue
		}

		sz := n.Size
		if isDir {
			sz = n.TotalSize
		}
		if opts.MinSize > 0 && sz < opts.MinSize {
			continue
		}
		if opts.MaxSize > 0 && sz > opts.MaxSize {
			continue
		}
		if extFilter != "" {
			if isDir || strings.ToLower(filepath.Ext(n.Name)) != extFilter {
				continue
			}
		}

		if len(terms) > 0 {
			haystack := strings.ToLower(n.Name)
			if opts.MatchPath {
				haystack = strings.ToLower(tree.Path(uint32(i)))
			}
			matched := true
			for _, t := range terms {
				if !strings.Contains(haystack, t) {
					matched = false
					break
				}
			}
			if !matched {
				continue
			}
		}

		fullPath := ""
		if scopePrefix != "" {
			fullPath = tree.Path(uint32(i))
			lp := strings.ToLower(fullPath)
			if lp != strings.TrimSuffix(scopePrefix, `\`) && !strings.HasPrefix(lp, scopePrefix) {
				continue
			}
		}

		total++
		if fullPath == "" {
			fullPath = tree.Path(uint32(i))
		}
		hits = append(hits, SearchHit{
			Path:      fullPath,
			Name:      n.Name,
			IsDir:     isDir,
			Size:      sz,
			ModTimeNs: n.ModTime,
		})
	}

	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Size != hits[j].Size {
			return hits[i].Size > hits[j].Size
		}
		return strings.ToLower(hits[i].Path) < strings.ToLower(hits[j].Path)
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}

	return SearchResult{
		Root:         tree.Root,
		Query:        opts.Query,
		TotalMatches: total,
		Hits:         hits,
	}
}
