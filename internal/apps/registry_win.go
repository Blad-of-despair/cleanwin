//go:build windows

package apps

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// InstalledApp represents an application discovered in Windows Registry Uninstall hives.
type InstalledApp struct {
	Name            string `json:"name"`
	Publisher       string `json:"publisher,omitempty"`
	Version         string `json:"version,omitempty"`
	InstallLocation string `json:"install_location,omitempty"`
	ReportedBytes   uint64 `json:"reported_bytes"`
	Source          string `json:"source"`
	SystemComponent bool   `json:"system_component,omitempty"`
}

type regHive struct {
	root   registry.Key
	path   string
	source string
}

// ListInstalled reads HKLM, WOW6432Node, and HKCU Uninstall registry keys and deduplicates entries.
func ListInstalled(includeSystem bool) ([]InstalledApp, error) {
	hives := []regHive{
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, "HKLM"},
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`, "HKLM-WOW64"},
		{registry.CURRENT_USER, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, "HKCU"},
	}

	byKey := make(map[string]InstalledApp, 128)
	for _, h := range hives {
		k, err := registry.OpenKey(h.root, h.path, registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			continue
		}
		subkeys, err := k.ReadSubKeyNames(-1)
		_ = k.Close()
		if err != nil {
			continue
		}
		for _, sub := range subkeys {
			sk, err := registry.OpenKey(h.root, h.path+`\`+sub, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			app, ok := readUninstallKey(sk, h.source)
			_ = sk.Close()
			if !ok {
				continue
			}
			if app.SystemComponent && !includeSystem {
				continue
			}
			dedupKey := strings.ToLower(strings.TrimSpace(app.Name))
			if prev, exists := byKey[dedupKey]; exists {
				if prev.InstallLocation == "" && app.InstallLocation != "" {
					prev.InstallLocation = app.InstallLocation
				}
				if app.ReportedBytes > prev.ReportedBytes {
					prev.ReportedBytes = app.ReportedBytes
				}
				if prev.Publisher == "" && app.Publisher != "" {
					prev.Publisher = app.Publisher
				}
				if prev.Version == "" && app.Version != "" {
					prev.Version = app.Version
				}
				byKey[dedupKey] = prev
			} else {
				byKey[dedupKey] = app
			}
		}
	}

	out := make([]InstalledApp, 0, len(byKey))
	for _, a := range byKey {
		out = append(out, a)
	}
	return out, nil
}

func readUninstallKey(k registry.Key, source string) (InstalledApp, bool) {
	name, _, err := k.GetStringValue("DisplayName")
	if err != nil || strings.TrimSpace(name) == "" {
		return InstalledApp{}, false
	}
	name = strings.TrimSpace(name)

	app := InstalledApp{
		Name:   name,
		Source: source,
	}
	if v, _, err := k.GetIntegerValue("SystemComponent"); err == nil && v == 1 {
		app.SystemComponent = true
	}
	if v, _, err := k.GetStringValue("Publisher"); err == nil {
		app.Publisher = strings.TrimSpace(v)
	}
	if v, _, err := k.GetStringValue("DisplayVersion"); err == nil {
		app.Version = strings.TrimSpace(v)
	}
	// Registry EstimatedSize is in KiB.
	if v, _, err := k.GetIntegerValue("EstimatedSize"); err == nil && v > 0 {
		app.ReportedBytes = v * 1024
	}
	if v, _, err := k.GetStringValue("InstallLocation"); err == nil {
		if cleaned := sanitizeInstallDir(v); cleaned != "" {
			app.InstallLocation = cleaned
		}
	}
	if app.InstallLocation == "" {
		if v, _, err := k.GetStringValue("DisplayIcon"); err == nil {
			if derived := dirFromIcon(v); derived != "" {
				app.InstallLocation = derived
			}
		}
	}
	return app, true
}

func sanitizeInstallDir(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.Trim(s, `"`)
	if s == "" {
		return ""
	}
	clean := filepath.Clean(s)
	if isSharedOrSystemRoot(clean) {
		return ""
	}
	if fi, err := os.Stat(clean); err != nil || !fi.IsDir() {
		return ""
	}
	return clean
}

func dirFromIcon(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if idx := strings.LastIndex(s, ","); idx > 0 {
		s = s[:idx]
	}
	s = strings.Trim(strings.TrimSpace(s), `"`)
	if s == "" {
		return ""
	}
	// Ignore generic Windows icon hosts or rundll references.
	lower := strings.ToLower(s)
	if strings.Contains(lower, "msiexec") || strings.Contains(lower, "rundll32") {
		return ""
	}
	if !strings.HasSuffix(lower, ".exe") && !strings.HasSuffix(lower, ".ico") && !strings.HasSuffix(lower, ".dll") {
		return ""
	}
	dir := filepath.Dir(filepath.Clean(s))
	if isSharedOrSystemRoot(dir) {
		return ""
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return ""
	}
	return dir
}
