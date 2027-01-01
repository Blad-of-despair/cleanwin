package fileops

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"

	"cleanwin/internal/scanner"
)

// BrokenShortcut describes a .lnk file whose local target path no longer exists.
type BrokenShortcut struct {
	Path   string `json:"path"`
	Target string `json:"target"`
}

// TidyReport lists empty directories and broken shortcuts found in a read-only sweep.
type TidyReport struct {
	Root            string           `json:"root"`
	EmptyDirs       []string         `json:"empty_dirs"`
	BrokenShortcuts []BrokenShortcut `json:"broken_shortcuts"`
}

// FindTidyItems scans tree for empty user directories and broken local .lnk shortcuts.
// Strictly read-only.
func FindTidyItems(tree *scanner.Tree, limit int) TidyReport {
	if limit <= 0 {
		limit = 100
	}
	var emptyDirs []string
	var broken []BrokenShortcut

	for i := 1; i < len(tree.Nodes); i++ {
		n := tree.Nodes[i]
		if n.IsReparse() || n.IsAccessDenied() {
			continue
		}
		if n.IsDir() {
			if n.FileCount == 0 && n.DirCount == 0 && len(emptyDirs) < limit {
				p := tree.Path(uint32(i))
				if !isSystemTidySkip(p) {
					emptyDirs = append(emptyDirs, p)
				}
			}
			continue
		}
		if len(broken) < limit && strings.EqualFold(filepath.Ext(n.Name), ".lnk") {
			p := tree.Path(uint32(i))
			if isSystemTidySkip(p) {
				continue
			}
			if target := readLnkLocalTarget(p); target != "" && looksLikeLocalPath(target) {
				if _, err := os.Stat(target); os.IsNotExist(err) {
					broken = append(broken, BrokenShortcut{Path: p, Target: target})
				}
			}
		}
	}

	return TidyReport{
		Root:            tree.Root,
		EmptyDirs:       emptyDirs,
		BrokenShortcuts: broken,
	}
}

func isSystemTidySkip(p string) bool {
	lower := strings.ToLower(p)
	return strings.Contains(lower, `:\windows\`) ||
		strings.Contains(lower, `\program files\`) ||
		strings.Contains(lower, `\program files (x86)\`) ||
		strings.Contains(lower, `\$recycle.bin\`) ||
		strings.Contains(lower, `\node_modules\`) ||
		strings.Contains(lower, `\.git\`)
}

func looksLikeLocalPath(s string) bool {
	return len(s) >= 3 && ((s[0] >= 'A' && s[0] <= 'Z') || (s[0] >= 'a' && s[0] <= 'z')) && s[1] == ':' && s[2] == '\\'
}

// readLnkLocalTarget parses the MS-SHLLINK LinkInfo local base path in pure Go (no COM/PowerShell).
func readLnkLocalTarget(path string) string {
	data, err := os.ReadFile(path)
	if err != nil || len(data) < 76 {
		return ""
	}
	// HeaderSize must be 0x4C (76 bytes).
	if binary.LittleEndian.Uint32(data[0:4]) != 0x4C {
		return ""
	}
	linkFlags := binary.LittleEndian.Uint32(data[20:24])
	const (
		hasLinkTargetIDList = 0x01
		hasLinkInfo         = 0x02
	)
	if linkFlags&hasLinkInfo == 0 {
		return ""
	}

	off := 76
	if linkFlags&hasLinkTargetIDList != 0 {
		if off+2 > len(data) {
			return ""
		}
		idListSize := int(binary.LittleEndian.Uint16(data[off : off+2]))
		off += 2 + idListSize
	}
	if off+28 > len(data) {
		return ""
	}
	infoSize := int(binary.LittleEndian.Uint32(data[off : off+4]))
	infoHdrSize := int(binary.LittleEndian.Uint32(data[off+4 : off+8]))
	infoFlags := binary.LittleEndian.Uint32(data[off+8 : off+12])
	if infoSize <= 0 || off+infoSize > len(data) || infoHdrSize < 28 {
		return ""
	}
	const volumeIDAndLocalBasePath = 0x01
	if infoFlags&volumeIDAndLocalBasePath == 0 {
		return ""
	}
	localOff := int(binary.LittleEndian.Uint32(data[off+16 : off+20]))
	if localOff <= 0 || off+localOff >= off+infoSize {
		return ""
	}
	start := off + localOff
	end := start
	for end < off+infoSize && data[end] != 0 {
		end++
	}
	return string(data[start:end])
}
