//go:build windows

package cleaner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// IsProtectedPath reports whether candidate is a Windows OS root, critical system directory,
// top-level shared program/data root, or user personal folder root that must never be deleted.
func IsProtectedPath(candidate string) (bool, string) {
	return isProtectedPath(candidate)
}

// isProtectedPath checks whether candidate is a Windows OS root, critical system directory,
// top-level shared program/data root, or user personal folder root that must NEVER be deleted
// (even if a user passes a misconfigured custom --rules file).
func isProtectedPath(candidate string) (bool, string) {
	clean := normalizeWinPath(candidate)

	// Drive roots (e.g. C:\, D:\)
	if len(clean) <= 3 && strings.HasSuffix(clean, `\`) {
		return true, "drive root"
	}

	// Exact-match roots (deleting the root itself is forbidden; explicitly scoped caches inside
	// e.g. %LOCALAPPDATA%\Temp or %ProgramFiles%\nodejs\node_modules\.orphan-XXXX are allowed).
	exactRoots := []struct {
		path   string
		reason string
	}{
		{envPath("SystemDrive", `C:\`), "system drive root"},
		{envPath("WINDIR", `C:\Windows`), "Windows directory"},
		{envPath("ProgramFiles", `C:\Program Files`), "Program Files root"},
		{envPath("ProgramFiles(x86)", `C:\Program Files (x86)`), "Program Files (x86) root"},
		{envPath("ProgramData", `C:\ProgramData`), "ProgramData root"},
		{filepath.Join(envPath("SystemDrive", `C:\`), "Users"), "Users root"},
		{envPath("USERPROFILE", ""), "user profile root"},
		{envPath("LOCALAPPDATA", ""), "LocalAppData root"},
		{envPath("APPDATA", ""), "AppData Roaming root"},
	}
	for _, r := range exactRoots {
		if r.path == "" {
			continue
		}
		if clean == normalizeWinPath(r.path) {
			return true, r.reason
		}
	}

	// Subtree-blocked directories: neither the directory nor anything inside it may be cleaned.
	winDir := normalizeWinPath(envPath("WINDIR", `C:\Windows`))
	blockedSubtrees := []struct {
		prefix string
		reason string
	}{
		{filepath.Join(winDir, "System32"), "Windows System32"},
		{filepath.Join(winDir, "SysWOW64"), "Windows SysWOW64"},
		{filepath.Join(winDir, "WinSxS"), "Windows WinSxS component store"},
		{filepath.Join(winDir, "Installer"), "Windows Installer database"},
		{filepath.Join(winDir, "Boot"), "Windows Boot files"},
		{filepath.Join(winDir, "Fonts"), "Windows Fonts"},
		{filepath.Join(winDir, "SystemApps"), "Windows SystemApps"},
		{filepath.Join(winDir, "servicing"), "Windows servicing store"},
	}
	if up := envPath("USERPROFILE", ""); up != "" {
		for _, folder := range []string{"Documents", "Desktop", "Pictures", "Videos", "Music", "Downloads", "OneDrive", ".ssh", ".gnupg"} {
			blockedSubtrees = append(blockedSubtrees, struct {
				prefix string
				reason string
			}{
				prefix: filepath.Join(up, folder),
				reason: "user personal folder (" + folder + ")",
			})
		}
	}
	for _, b := range blockedSubtrees {
		p := normalizeWinPath(b.prefix)
		if clean == p || strings.HasPrefix(clean, p+`\`) {
			return true, b.reason
		}
	}

	return false, ""
}

func envPath(key, fallback string) string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	return filepath.Clean(v)
}

func normalizeWinPath(p string) string {
	clean := filepath.Clean(p)
	lower := strings.ToLower(clean)
	// Trim trailing backslash except for drive roots like c:\
	if len(lower) > 3 && strings.HasSuffix(lower, `\`) {
		lower = strings.TrimRight(lower, `\`)
	}
	return lower
}

func verifyResolvedContainment(cleanTarget, cleanRoot string) error {
	resolvedTarget, err := filepath.EvalSymlinks(cleanTarget)
	if err != nil {
		return fmt.Errorf("cannot resolve target path %s: %w", cleanTarget, err)
	}
	resolvedRoot, err := filepath.EvalSymlinks(cleanRoot)
	if err != nil {
		return fmt.Errorf("cannot resolve allowed root %s: %w", cleanRoot, err)
	}
	if blocked, reason := isProtectedPath(resolvedTarget); blocked {
		return fmt.Errorf("refusing protected %s (%s)", reason, resolvedTarget)
	}
	rel, err := filepath.Rel(normalizeWinPath(resolvedRoot), normalizeWinPath(resolvedTarget))
	if err != nil || rel == ".." || strings.HasPrefix(rel, `..\`) {
		return fmt.Errorf("resolved target %s escapes resolved root %s (possible parent junction/symlink)", resolvedTarget, resolvedRoot)
	}
	return nil
}
