package report

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// FormatBytes renders byte counts in concise binary-friendly decimal units (B, KB, MB, GB, TB).
func FormatBytes(b uint64) string {
	const unit = 1024.0
	if b < 1024 {
		return fmt.Sprintf("%d B", b)
	}
	val := float64(b)
	units := []string{"KB", "MB", "GB", "TB", "PB"}
	i := -1
	for val >= unit && i < len(units)-1 {
		val /= unit
		i++
	}
	if val >= 100 {
		return fmt.Sprintf("%.0f %s", val, units[i])
	}
	if val >= 10 {
		return fmt.Sprintf("%.1f %s", val, units[i])
	}
	return fmt.Sprintf("%.2f %s", val, units[i])
}

// FormatDuration renders durations crisply (e.g. 0.42s, 3.1s, 1m12s).
func FormatDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%.2fs", d.Seconds())
	}
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return d.Round(time.Second).String()
}

// ShortenPath collapses %LOCALAPPDATA%, %APPDATA%, and %USERPROFILE% prefixes for readability.
func ShortenPath(p string) string {
	repl := [][2]string{
		{os.Getenv("LOCALAPPDATA"), "%LOCALAPPDATA%"},
		{os.Getenv("APPDATA"), "%APPDATA%"},
		{os.Getenv("USERPROFILE"), "%USERPROFILE%"},
	}
	lower := strings.ToLower(p)
	for _, r := range repl {
		if r[0] == "" {
			continue
		}
		prefix := strings.ToLower(r[0])
		if strings.HasPrefix(lower, prefix) {
			return r[1] + p[len(r[0]):]
		}
	}
	return p
}
