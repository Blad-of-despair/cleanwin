package fileops

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"cleanwin/internal/scanner"
)

// ProjectArtifact represents one regenerable build or dependency folder inside a dev project.
type ProjectArtifact struct {
	ProjectRoot string `json:"project_root"`
	Kind        string `json:"kind"` // e.g. node_modules, target, .venv, dist, .next, bin/obj
	Path        string `json:"path"`
	Size        uint64 `json:"size_bytes"`
	FileCount   uint64 `json:"file_count"`
	AgeDays     int    `json:"age_days"`
	Stale       bool   `json:"stale"`
}

// ProjectsReport aggregates discovered dev-project bloat sorted largest-first.
type ProjectsReport struct {
	Root         string            `json:"root"`
	OlderThanDay int               `json:"older_than_days"`
	TotalBytes   uint64            `json:"total_bytes"`
	StaleBytes   uint64            `json:"stale_bytes"`
	Artifacts    []ProjectArtifact `json:"artifacts"`
}

// FindProjectBloat scans tree for regenerable dev dependency/build folders validated by project marker files.
// Never deletes anything automatically.
func FindProjectBloat(tree *scanner.Tree, olderThanDays int, now time.Time) ProjectsReport {
	if now.IsZero() {
		now = time.Now()
	}
	if olderThanDays <= 0 {
		olderThanDays = 14
	}

	var artifacts []ProjectArtifact
	var totalBytes, staleBytes uint64

	// Avoid nested node_modules/node_modules spam by skipping entries whose ancestor matched.
	for i := 1; i < len(tree.Nodes); i++ {
		n := tree.Nodes[i]
		if !n.IsDir() || n.TotalSize == 0 {
			continue
		}
		name := strings.ToLower(n.Name)
		if !isCandidateArtifact(name) {
			continue
		}
		full := tree.Path(uint32(i))
		lowerFull := strings.ToLower(full)
		// Skip global npm/system directories and nested node_modules inside node_modules.
		if strings.Contains(lowerFull, `\appdata\roaming\npm\`) ||
			strings.Contains(lowerFull, `\program files\nodejs\`) ||
			strings.Contains(lowerFull, `\windows\`) {
			continue
		}
		parentDir := filepath.Dir(full)
		if strings.Contains(strings.ToLower(parentDir), `\node_modules\`) ||
			strings.HasSuffix(strings.ToLower(parentDir), `\node_modules`) {
			continue
		}

		kind := classifyProjectArtifact(name, parentDir)
		if kind == "" {
			continue
		}
		ageDays := 0
		if n.ModTime > 0 {
			age := now.Sub(time.Unix(0, n.ModTime))
			if age > 0 {
				ageDays = int(age.Hours() / 24)
			}
		}
		stale := ageDays >= olderThanDays
		totalBytes += n.TotalSize
		if stale {
			staleBytes += n.TotalSize
		}
		artifacts = append(artifacts, ProjectArtifact{
			ProjectRoot: parentDir,
			Kind:        kind,
			Path:        full,
			Size:        n.TotalSize,
			FileCount:   n.FileCount,
			AgeDays:     ageDays,
			Stale:       stale,
		})
	}

	sort.Slice(artifacts, func(i, j int) bool {
		if artifacts[i].Size != artifacts[j].Size {
			return artifacts[i].Size > artifacts[j].Size
		}
		return strings.ToLower(artifacts[i].Path) < strings.ToLower(artifacts[j].Path)
	})

	return ProjectsReport{
		Root:         tree.Root,
		OlderThanDay: olderThanDays,
		TotalBytes:   totalBytes,
		StaleBytes:   staleBytes,
		Artifacts:    artifacts,
	}
}

func isCandidateArtifact(lowerName string) bool {
	switch lowerName {
	case "node_modules", "target", ".venv", "venv", "dist", ".next", "build", "bin", "obj", "__pycache__":
		return true
	default:
		return false
	}
}

func classifyProjectArtifact(lowerName, projectDir string) string {
	exists := func(names ...string) bool {
		for _, fn := range names {
			if _, err := os.Stat(filepath.Join(projectDir, fn)); err == nil {
				return true
			}
		}
		return false
	}
	hasGlob := func(pattern string) bool {
		m, _ := filepath.Glob(filepath.Join(projectDir, pattern))
		return len(m) > 0
	}

	switch lowerName {
	case "node_modules":
		if exists("package.json") {
			return "node_modules"
		}
	case "target":
		if exists("Cargo.toml", "pom.xml") {
			return "target"
		}
	case ".venv", "venv":
		if exists("pyproject.toml", "requirements.txt", "setup.py") {
			return "python-venv"
		}
	case "dist", ".next", "build":
		if exists("package.json") {
			return lowerName
		}
	case "bin", "obj":
		if hasGlob("*.csproj") || hasGlob("*.fsproj") {
			return "dotnet-" + lowerName
		}
	case "__pycache__":
		return "pycache"
	}
	return ""
}
