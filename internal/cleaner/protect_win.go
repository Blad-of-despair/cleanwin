//go:build windows

package cleaner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// IsAdminOnlyPath reports whether candidate is inside a critical Windows OS directory
// (such as System32, SysWOW64, WinSxS, Boot, Recovery, etc.) that should require
// Administrator elevation before browsing, opening, or modifying in CleanWin Explorer.
func IsAdminOnlyPath(candidate string) (bool, string) {
	clean := normalizeWinPath(candidate)
	winDir := normalizeWinPath(envPath("WINDIR", `C:\Windows`))
	sysDrive := normalizeWinPath(envPath("SystemDrive", `C:\`))
	if !strings.HasSuffix(sysDrive, `\`) {
		sysDrive += `\`
	}
	progData := normalizeWinPath(envPath("ProgramData", `C:\ProgramData`))

	adminSubtrees := []struct {
		prefix string
		reason string
	}{
		{filepath.Join(winDir, "System32"), "Windows System32"},
		{filepath.Join(winDir, "SysWOW64"), "Windows SysWOW64"},
		{filepath.Join(winDir, "WinSxS"), "Windows WinSxS component store"},
		{filepath.Join(winDir, "Boot"), "Windows Boot files"},
		{filepath.Join(winDir, "servicing"), "Windows servicing store"},
		{filepath.Join(winDir, "SystemApps"), "Windows SystemApps"},
		{filepath.Join(winDir, "Installer"), "Windows Installer database"},
		{filepath.Join(winDir, "Security"), "Windows Security database"},
		{filepath.Join(sysDrive, "System Volume Information"), "System Volume Information"},
		{filepath.Join(sysDrive, "Recovery"), "Windows Recovery partition data"},
		{filepath.Join(sysDrive, "$Recycle.Bin"), "System Recycle Bin store"},
		{filepath.Join(progData, "Microsoft", "Windows Defender"), "Windows Defender core files"},
	}

	for _, b := range adminSubtrees {
		p := normalizeWinPath(b.prefix)
		if clean == p || strings.HasPrefix(clean, p+`\`) {
			return true, b.reason
		}
	}
	return false, ""
}

// IsProtectedPath reports whether candidate is a Windows OS root, critical system directory,
// top-level shared program/data root, or user personal folder root/subtree that automated
// bulk cleanup must never delete.
func IsProtectedPath(candidate string) (bool, string) {
	return isProtectedPath(candidate, true)
}

// IsInteractiveProtectedPath checks whether an explicit interactive user action in CleanWin Explorer
// (Delete, Rename, Save) should be blocked. Unlike automated bulk cleaning, users are allowed to
// delete, rename, or edit files and subfolders INSIDE their personal folders (Documents, Desktop,
// Downloads, Pictures, Videos, Music, OneDrive), while drive roots, OS system subtrees, and the
// exact top-level folder roots remain protected.
func IsInteractiveProtectedPath(candidate string) (bool, string) {
	return isProtectedPath(candidate, false)
}

// isProtectedPath checks whether candidate is a Windows OS root, critical system directory,
// top-level shared program/data root, or (when blockPersonalSubtrees is true) user personal folder subtree.
func isProtectedPath(candidate string, blockPersonalSubtrees bool) (bool, string) {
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
	if up := envPath("USERPROFILE", ""); up != "" && !blockPersonalSubtrees {
		// In interactive mode, protect only the exact top-level personal folder roots,
		// not individual files or subfolders inside them.
		for _, folder := range []string{"Documents", "Desktop", "Pictures", "Videos", "Music", "Downloads", "OneDrive", ".ssh", ".gnupg"} {
			exactRoots = append(exactRoots, struct {
				path   string
				reason string
			}{
				path:   filepath.Join(up, folder),
				reason: "user personal folder root (" + folder + ")",
			})
		}
	}
	for _, r := range exactRoots {
		if r.path == "" {
			continue
		}
		if clean == normalizeWinPath(r.path) {
			return true, r.reason
		}
	}

	// Subtree-blocked directories: neither the directory nor anything inside it may be deleted.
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
	if up := envPath("USERPROFILE", ""); up != "" && blockPersonalSubtrees {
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
	if blocked, reason := isProtectedPath(resolvedTarget, true); blocked {
		return fmt.Errorf("refusing protected %s (%s)", reason, resolvedTarget)
	}
	rel, err := filepath.Rel(normalizeWinPath(resolvedRoot), normalizeWinPath(resolvedTarget))
	if err != nil || rel == ".." || strings.HasPrefix(rel, `..\`) {
		return fmt.Errorf("resolved target %s escapes resolved root %s (possible parent junction/symlink)", resolvedTarget, resolvedRoot)
	}
	return nil
}
