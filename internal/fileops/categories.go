package fileops

import (
	"path/filepath"
	"sort"
	"strings"

	"cleanwin/internal/scanner"
)

// CategorySummary summarizes disk usage for a single logical storage bucket.
type CategorySummary struct {
	Name      string  `json:"name"`
	Size      uint64  `json:"size_bytes"`
	FileCount uint64  `json:"file_count"`
	SharePct  float64 `json:"share_pct"`
	Note      string  `json:"note,omitempty"`
}

// CategoriesReport bundles mutually exclusive storage buckets summing to TotalBytes.
type CategoriesReport struct {
	Root       string            `json:"root"`
	TotalBytes uint64            `json:"total_bytes"`
	TotalFiles uint64            `json:"total_files"`
	Categories []CategorySummary `json:"categories"`
}

var mediaExts = map[string]bool{
	".mp4": true, ".mkv": true, ".avi": true, ".mov": true, ".wmv": true, ".webm": true,
	".mp3": true, ".wav": true, ".flac": true, ".m4a": true, ".aac": true, ".ogg": true,
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".bmp": true, ".heic": true, ".raw": true,
	".zip": true, ".7z": true, ".rar": true, ".tar": true, ".gz": true, ".iso": true, ".dmg": true,
}

var docCodeExts = map[string]bool{
	".pdf": true, ".doc": true, ".docx": true, ".xls": true, ".xlsx": true, ".ppt": true, ".pptx": true,
	".md": true, ".txt": true, ".csv": true, ".rtf": true,
	".go": true, ".js": true, ".ts": true, ".tsx": true, ".jsx": true, ".py": true, ".rs": true,
	".java": true, ".c": true, ".cpp": true, ".h": true, ".cs": true, ".sql": true, ".json": true, ".yaml": true, ".yml": true,
}

// Categorize classifies every file in tree into one mutually exclusive bucket (no double-counting).
func Categorize(tree *scanner.Tree) CategoriesReport {
	type bucket struct {
		name  string
		note  string
		size  uint64
		files uint64
	}
	order := []string{
		"Disposable Temp & Crash Dumps",
		"Dev Caches & Packages",
		"AI Models",
		"OS & System Files",
		"Installed Apps",
		"Media & Archives",
		"Documents & Code",
		"App Data & Other",
	}
	notes := map[string]string{
		"Disposable Temp & Crash Dumps": "Temp, CrashDumps, WER",
		"Dev Caches & Packages":         "npm/pnpm/go/playwright/VSIX/node_modules",
		"AI Models":                     "Ollama, Chrome OptGuide, Hugging Face",
		"OS & System Files":             "Windows, pagefile/hiberfil, WinSxS",
		"Installed Apps":                "Program Files, AppData\\Local\\Programs",
		"Media & Archives":              "Video, audio, images, zip/iso",
		"Documents & Code":              "Docs, PDFs, source files",
		"App Data & Other":              "Profiles, databases, misc files",
	}
	buckets := make(map[string]*bucket, len(order))
	for _, name := range order {
		buckets[name] = &bucket{name: name, note: notes[name]}
	}

	var totalBytes, totalFiles uint64
	for i := 1; i < len(tree.Nodes); i++ {
		n := tree.Nodes[i]
		if n.IsDir() || n.Size == 0 {
			continue
		}
		totalBytes += n.Size
		totalFiles++

		lowerPath := strings.ToLower(tree.Path(uint32(i)))
		ext := strings.ToLower(filepath.Ext(n.Name))
		b := classifyFile(lowerPath, ext)
		bk := buckets[b]
		bk.size += n.Size
		bk.files++
	}

	denom := float64(totalBytes)
	if denom <= 0 {
		denom = 1
	}
	out := make([]CategorySummary, 0, len(order))
	for _, name := range order {
		bk := buckets[name]
		if bk.size == 0 && bk.files == 0 {
			continue
		}
		out = append(out, CategorySummary{
			Name:      bk.name,
			Size:      bk.size,
			FileCount: bk.files,
			SharePct:  float64(bk.size) * 100 / denom,
			Note:      bk.note,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Size > out[j].Size })

	return CategoriesReport{
		Root:       tree.Root,
		TotalBytes: totalBytes,
		TotalFiles: totalFiles,
		Categories: out,
	}
}

func classifyFile(lowerPath, ext string) string {
	switch {
	case strings.Contains(lowerPath, `\appdata\local\temp\`) ||
		strings.Contains(lowerPath, `\appdata\local\crashdumps\`) ||
		strings.Contains(lowerPath, `\windows\wer\`):
		return "Disposable Temp & Crash Dumps"

	case strings.Contains(lowerPath, `\appdata\local\npm-cache\`) ||
		strings.Contains(lowerPath, `\appdata\local\pnpm-cache\`) ||
		strings.Contains(lowerPath, `\appdata\local\go-build\`) ||
		strings.Contains(lowerPath, `\appdata\local\ms-playwright\`) ||
		strings.Contains(lowerPath, `\.cache\puppeteer\`) ||
		strings.Contains(lowerPath, `\code\cachedextensionvsixs\`) ||
		strings.Contains(lowerPath, `\code\cacheddata\`) ||
		strings.Contains(lowerPath, `\appdata\local\pip\cache\`) ||
		strings.Contains(lowerPath, `\nuget\v3-cache\`) ||
		strings.Contains(lowerPath, `\.gradle\caches\`) ||
		strings.Contains(lowerPath, `\.cargo\registry\cache\`) ||
		strings.Contains(lowerPath, `\node_modules\`):
		return "Dev Caches & Packages"

	case strings.Contains(lowerPath, `\.ollama\models\`) ||
		strings.Contains(lowerPath, `\optguideondevicemodel\`) ||
		strings.Contains(lowerPath, `\.cache\huggingface\`):
		return "AI Models"

	case strings.Contains(lowerPath, `:\windows\`) ||
		strings.HasSuffix(lowerPath, `\pagefile.sys`) ||
		strings.HasSuffix(lowerPath, `\hiberfil.sys`) ||
		strings.HasSuffix(lowerPath, `\swapfile.sys`) ||
		strings.Contains(lowerPath, `\$recycle.bin\`) ||
		strings.Contains(lowerPath, `\system volume information\`):
		return "OS & System Files"

	case strings.Contains(lowerPath, `:\program files\`) ||
		strings.Contains(lowerPath, `:\program files (x86)\`) ||
		strings.Contains(lowerPath, `\appdata\local\programs\`):
		return "Installed Apps"

	case mediaExts[ext]:
		return "Media & Archives"

	case docCodeExts[ext] || strings.Contains(lowerPath, `\documents\`) || strings.Contains(lowerPath, `\desktop\`):
		return "Documents & Code"

	default:
		return "App Data & Other"
	}
}
