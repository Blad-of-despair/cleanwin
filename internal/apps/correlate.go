package apps

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"cleanwin/internal/scanner"
)

// AppUsage compares Windows registry ReportedBytes against actual on-disk footprint.
type AppUsage struct {
	Name          string   `json:"name"`
	Publisher     string   `json:"publisher,omitempty"`
	Version       string   `json:"version,omitempty"`
	ReportedBytes uint64   `json:"reported_bytes"`
	ProgramBytes  uint64   `json:"program_bytes"`
	DataBytes     uint64   `json:"data_bytes"`
	ActualBytes   uint64   `json:"actual_bytes"`
	DiffBytes     int64    `json:"diff_bytes"` // Actual - Reported
	ProgramPath   string   `json:"program_path,omitempty"`
	DataPaths     []string `json:"data_paths,omitempty"`
}

// Report bundles the full per-app storage correlation output.
type Report struct {
	Root           string     `json:"root"`
	ElapsedMs      int64      `json:"elapsed_ms"`
	TotalReported  uint64     `json:"total_reported_bytes"`
	TotalActual    uint64     `json:"total_actual_bytes"`
	AppCount       int        `json:"app_count"`
	Apps           []AppUsage `json:"apps"`
	MissingReports int        `json:"missing_reported_count"`
}

// EnvRoots holds user/system base paths used to match AppData and dot-folder footprints.
type EnvRoots struct {
	LocalAppData string
	RoamingData  string
	ProgramData  string
	UserProfile  string
}

// DefaultEnvRoots reads standard Windows path environment variables.
func DefaultEnvRoots() EnvRoots {
	return EnvRoots{
		LocalAppData: os.Getenv("LOCALAPPDATA"),
		RoamingData:  os.Getenv("APPDATA"),
		ProgramData:  os.Getenv("ProgramData"),
		UserProfile:  os.Getenv("USERPROFILE"),
	}
}

type dirEntryInfo struct {
	path string
	size uint64
}

type aliasRule struct {
	nameContains string
	subpaths     []string // relative to env roots (prefixed by local:, roaming:, programdata:, home:)
}

var knownAliases = []aliasRule{
	{nameContains: "visual studio code", subpaths: []string{"roaming:Code", "local:Programs\\Microsoft VS Code", "home:.vscode"}},
	{nameContains: "google chrome", subpaths: []string{"local:Google\\Chrome"}},
	{nameContains: "microsoft edge", subpaths: []string{"local:Microsoft\\Edge"}},
	{nameContains: "brave", subpaths: []string{"local:BraveSoftware\\Brave-Browser"}},
	{nameContains: "node.js", subpaths: []string{"local:npm-cache", "roaming:npm", "local:pnpm-cache"}},
	{nameContains: "ollama", subpaths: []string{"home:.ollama", "local:Programs\\Ollama"}},
	{nameContains: "android studio", subpaths: []string{"local:Android", "home:.android", "home:.gradle"}},
	{nameContains: "docker desktop", subpaths: []string{"local:Docker", "home:.docker"}},
	{nameContains: "claude", subpaths: []string{"local:Claude-3p", "local:AnthropicClaude", "roaming:Claude"}},
	{nameContains: "python", subpaths: []string{"local:pip"}},
	{nameContains: "go programming language", subpaths: []string{"local:go-build"}},
	{nameContains: "mongodb", subpaths: []string{"local:MongoDB", "roaming:MongoDB"}},
	{nameContains: "discord", subpaths: []string{"local:Discord", "roaming:discord"}},
	{nameContains: "spotify", subpaths: []string{"local:Spotify", "roaming:Spotify"}},
	{nameContains: "steam", subpaths: []string{"local:Steam"}},
	{nameContains: "slack", subpaths: []string{"local:slack", "roaming:Slack"}},
	{nameContains: "figma", subpaths: []string{"local:Figma", "roaming:Figma"}},
	{nameContains: "postman", subpaths: []string{"local:Postman", "roaming:Postman"}},
	{nameContains: "notion", subpaths: []string{"roaming:Notion"}},
}

var genericTokens = map[string]bool{
	"app": true, "apps": true, "pro": true, "the": true, "for": true,
	"inc": true, "llc": true, "ltd": true, "corp": true, "co": true,
	"microsoft": true, "windows": true, "google": true, "android": true,
	"adobe": true, "intel": true, "nvidia": true, "oracle": true, "apple": true,
	"meta": true, "mongodb": true, "python": true, "java": true,
	"software": true, "technologies": true,
	"setup": true, "update": true, "updater": true, "client": true,
	"desktop": true, "server": true, "runtime": true, "redistributable": true,
	"x64": true, "x86": true, "bit": true, "win": true, "installer": true,
	"driver": true, "drivers": true, "service": true, "services": true,
	"plugin": true, "plugins": true, "extension": true, "tool": true, "tools": true,
	"studio": true, "code": true, "language": true, "programming": true,
	"edition": true, "community": true, "preview": true, "version": true,
	"sdk": true, "kit": true, "development": true, "framework": true, "core": true,
}

func isSharedOrSystemRoot(p string) bool {
	lower := strings.ToLower(strings.TrimRight(filepath.Clean(p), `\`))
	if len(lower) <= 2 && strings.HasSuffix(lower, ":") {
		return true
	}
	roots := []string{
		os.Getenv("WINDIR"),
		os.Getenv("ProgramFiles"),
		os.Getenv("ProgramFiles(x86)"),
		os.Getenv("ProgramData"),
		os.Getenv("USERPROFILE"),
		os.Getenv("LOCALAPPDATA"),
		os.Getenv("APPDATA"),
	}
	for _, r := range roots {
		if r == "" {
			continue
		}
		if lower == strings.ToLower(strings.TrimRight(filepath.Clean(r), `\`)) {
			return true
		}
	}
	if strings.HasSuffix(lower, `\system32`) || strings.HasSuffix(lower, `\syswow64`) || strings.HasSuffix(lower, `\programs`) {
		return true
	}
	if strings.Contains(lower, `\windows\system32`) || strings.Contains(lower, `\windows\syswow64`) {
		return true
	}
	return false
}

// Correlate matches installed registry apps against a scanned Tree in memory.
func Correlate(installed []InstalledApp, tree *scanner.Tree, env EnvRoots, sortBy string) Report {
	pathSize := make(map[string]dirEntryInfo, 4096)
	childByRoot := map[string][]dirEntryInfo{}

	watchRoots := make(map[string]string)
	addWatch := func(label, p string) {
		if p == "" {
			return
		}
		watchRoots[normalizeKey(p)] = label
	}
	addWatch("local", env.LocalAppData)
	addWatch("roaming", env.RoamingData)
	addWatch("programdata", env.ProgramData)
	addWatch("home", env.UserProfile)

	// One linear pass over tree directories builds lookup maps for instant correlation.
	for i := 0; i < len(tree.Nodes); i++ {
		n := tree.Nodes[i]
		if !n.IsDir() || n.TotalSize == 0 {
			continue
		}
		full := tree.Path(uint32(i))
		key := normalizeKey(full)
		pathSize[key] = dirEntryInfo{path: full, size: n.TotalSize}

		if n.Parent != scanner.NoParent {
			parentKey := normalizeKey(tree.Path(n.Parent))
			if label, ok := watchRoots[parentKey]; ok {
				if label == "home" && !strings.HasPrefix(n.Name, ".") {
					continue
				}
				childByRoot[parentKey] = append(childByRoot[parentKey], dirEntryInfo{path: full, size: n.TotalSize})
			}
		}
	}

	resolveAlias := func(spec string) string {
		parts := strings.SplitN(spec, ":", 2)
		if len(parts) != 2 {
			return ""
		}
		var base string
		switch parts[0] {
		case "local":
			base = env.LocalAppData
		case "roaming":
			base = env.RoamingData
		case "programdata":
			base = env.ProgramData
		case "home":
			base = env.UserProfile
		}
		if base == "" {
			return ""
		}
		return filepath.Join(base, parts[1])
	}

	out := make([]AppUsage, 0, len(installed))
	globalCounted := make(map[string]bool, 256)
	var totalReported, totalActual uint64
	missingReported := 0

	for _, app := range installed {
		u := AppUsage{
			Name:          app.Name,
			Publisher:     app.Publisher,
			Version:       app.Version,
			ReportedBytes: app.ReportedBytes,
		}
		if app.ReportedBytes == 0 {
			missingReported++
		}

		// Track matched paths per app to prevent nested double-counting.
		matchedPaths := make([]string, 0, 6)
		addUnique := func(candidate string) (uint64, bool) {
			ck := normalizeKey(candidate)
			info, ok := pathSize[ck]
			if !ok || info.size == 0 {
				return 0, false
			}
			for _, existing := range matchedPaths {
				ek := normalizeKey(existing)
				if ck == ek || strings.HasPrefix(ck, ek+`\`) || strings.HasPrefix(ek, ck+`\`) {
					return 0, false
				}
			}
			matchedPaths = append(matchedPaths, info.path)
			return info.size, true
		}

		// 1. Program install directory.
		if app.InstallLocation != "" && !isSharedOrSystemRoot(app.InstallLocation) {
			if sz, ok := addUnique(app.InstallLocation); ok {
				u.ProgramBytes = sz
				u.ProgramPath = app.InstallLocation
			}
		}

		// 2. Curated alias folders (exact high-confidence matches).
		lowerName := strings.ToLower(app.Name)
		for _, ar := range knownAliases {
			if strings.Contains(lowerName, ar.nameContains) {
				for _, sp := range ar.subpaths {
					target := resolveAlias(sp)
					if target == "" {
						continue
					}
					if sz, ok := addUnique(target); ok {
						if strings.Contains(strings.ToLower(target), `\programs\`) && u.ProgramBytes == 0 {
							u.ProgramBytes += sz
							u.ProgramPath = target
						} else {
							u.DataBytes += sz
							u.DataPaths = append(u.DataPaths, target)
						}
					}
				}
			}
		}

		// 3. Conservative exact folder-name match inside LocalAppData / Roaming / ProgramData / dot-home.
		tokens := appMatchTokens(app.Name)
		for _, label := range []string{"local", "roaming", "programdata", "home"} {
			var rootPath string
			switch label {
			case "local":
				rootPath = env.LocalAppData
			case "roaming":
				rootPath = env.RoamingData
			case "programdata":
				rootPath = env.ProgramData
			case "home":
				rootPath = env.UserProfile
			}
			if rootPath == "" {
				continue
			}
			for _, entry := range childByRoot[normalizeKey(rootPath)] {
				base := strings.ToLower(strings.TrimPrefix(filepath.Base(entry.path), "."))
				if tokens[base] {
					if sz, ok := addUnique(entry.path); ok {
						u.DataBytes += sz
						u.DataPaths = append(u.DataPaths, entry.path)
					}
				}
			}
		}

		u.ActualBytes = u.ProgramBytes + u.DataBytes
		u.DiffBytes = int64(u.ActualBytes) - int64(u.ReportedBytes)
		totalReported += u.ReportedBytes
		// Deduplicate shared paths (e.g. Office + OneNote sharing C:\Program Files\Microsoft Office) in grand total.
		for _, mp := range matchedPaths {
			mk := normalizeKey(mp)
			if !globalCounted[mk] {
				globalCounted[mk] = true
				totalActual += pathSize[mk].size
			}
		}
		out = append(out, u)
	}

	switch strings.ToLower(strings.TrimSpace(sortBy)) {
	case "reported":
		sort.Slice(out, func(i, j int) bool {
			if out[i].ReportedBytes != out[j].ReportedBytes {
				return out[i].ReportedBytes > out[j].ReportedBytes
			}
			return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
		})
	case "diff":
		sort.Slice(out, func(i, j int) bool {
			if out[i].DiffBytes != out[j].DiffBytes {
				return out[i].DiffBytes > out[j].DiffBytes
			}
			return out[i].ActualBytes > out[j].ActualBytes
		})
	case "name":
		sort.Slice(out, func(i, j int) bool {
			return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
		})
	default: // "actual"
		sort.Slice(out, func(i, j int) bool {
			if out[i].ActualBytes != out[j].ActualBytes {
				return out[i].ActualBytes > out[j].ActualBytes
			}
			if out[i].ReportedBytes != out[j].ReportedBytes {
				return out[i].ReportedBytes > out[j].ReportedBytes
			}
			return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
		})
	}

	return Report{
		Root:           tree.Root,
		TotalReported:  totalReported,
		TotalActual:    totalActual,
		AppCount:       len(out),
		Apps:           out,
		MissingReports: missingReported,
	}
}

func appMatchTokens(name string) map[string]bool {
	tokens := make(map[string]bool)
	clean := strings.ToLower(strings.TrimSpace(name))
	if len(clean) >= 4 && !genericTokens[clean] {
		tokens[clean] = true
		tokens[strings.ReplaceAll(clean, " ", "")] = true
	}
	// First word if sufficiently distinctive and NOT a multi-word OS/vendor product name
	// like "Google Keep" or "Android Developer Verifier".
	fields := strings.FieldsFunc(clean, func(r rune) bool {
		return r == ' ' || r == '-' || r == '_' || r == '(' || r == ')' || r == '/'
	})
	if len(fields) > 0 {
		first := fields[0]
		singleWord := len(fields) == 1
		secondIsVersion := len(fields) >= 2 && (fields[1] == "version" || fields[1] == "x64" || fields[1] == "x86" || isVersionLike(fields[1]) || genericTokens[fields[1]])
		if (singleWord || secondIsVersion) && len(first) >= 4 && !genericTokens[first] && !isVersionLike(first) {
			tokens[first] = true
		}
	}
	return tokens
}

func isVersionLike(s string) bool {
	if s == "" {
		return false
	}
	hasDigit := false
	for _, r := range s {
		if r >= '0' && r <= '9' {
			hasDigit = true
		} else if r != '.' {
			return false
		}
	}
	return hasDigit
}

func normalizeKey(p string) string {
	return strings.ToLower(strings.TrimRight(filepath.Clean(p), `\`))
}
