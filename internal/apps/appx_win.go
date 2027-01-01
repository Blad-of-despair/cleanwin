//go:build windows

package apps

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

type appxRecord struct {
	Name            string `json:"Name"`
	Publisher       string `json:"Publisher"`
	Version         string `json:"Version"`
	InstallLocation string `json:"InstallLocation"`
}

// ListAppxPackages queries installed Microsoft Store / MSIX packages (best-effort, 8s timeout).
func ListAppxPackages() []InstalledApp {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "powershell.exe",
		"-NoProfile", "-NonInteractive", "-Command",
		"Get-AppxPackage | Where-Object { $_.InstallLocation -and -not $_.IsFramework } | Select-Object Name,Publisher,Version,InstallLocation | ConvertTo-Json -Compress",
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	raw, err := cmd.Output()
	if err != nil || len(raw) == 0 {
		return nil
	}

	var recs []appxRecord
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &recs); err != nil {
			return nil
		}
	} else if strings.HasPrefix(trimmed, "{") {
		var single appxRecord
		if err := json.Unmarshal([]byte(trimmed), &single); err != nil {
			return nil
		}
		recs = []appxRecord{single}
	}

	out := make([]InstalledApp, 0, len(recs))
	for _, r := range recs {
		name := strings.TrimSpace(r.Name)
		if name == "" {
			continue
		}
		// Skip internal Windows Shell Experience packages unless explicitly requested.
		lower := strings.ToLower(name)
		if strings.HasPrefix(lower, "microsoft.windows.") || strings.HasPrefix(lower, "microsoft.vclibs") {
			continue
		}
		loc := strings.TrimSpace(r.InstallLocation)
		if loc != "" {
			if fi, err := os.Stat(loc); err != nil || !fi.IsDir() {
				loc = ""
			}
		}
		out = append(out, InstalledApp{
			Name:            name,
			Publisher:       strings.TrimSpace(r.Publisher),
			Version:         strings.TrimSpace(r.Version),
			InstallLocation: loc,
			Source:          "MSIX",
		})
	}
	return out
}
