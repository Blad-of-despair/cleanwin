# cleanwin

Fast, open-source Windows disk analyzer and safe-cleaner written in Go. Ships as a single zero-bloat `.exe` binary with no CGO and minimal dependencies (`stdlib` + `golang.org/x/sys/windows`).

## Why

Windows Settings misses large developer and app caches (`npm-cache`, `CachedExtensionVSIXs`, Playwright browsers, orphaned npm staging folders, crash dumps, stale temp files). `cleanwin` separates safe disposable leftovers from re-downloadable caches and active user data using explicit, auditable rules and safety tiers.

## Safety Tiers

| Tier | Name | Meaning | Bulk-cleanable |
|---|---|---|---|
| 0 | `safe` | Disposable leftovers (crash dumps, cached VSIXs, >24h temp files, orphaned npm temp folders) | `--tier safe` |
| 1 | `cache` | Re-downloadable tool/package caches (`npm-cache`, `ms-playwright`, `pip`, `go-build`, etc.) | `--tier cache` |
| 2 | `review` | Large app-managed payloads (`Claude-3p\vm_bundles`, Hugging Face hub) | Explicit `--rule <id>` only |
| — | `protected` | System dirs, user documents, source trees, locked files | Hard-blocked |

Dry-run is always the default. Pass `--apply` to delete.

## Quick Start

```powershell
# Build a single stripped binary
go build -trimpath -ldflags="-s -w" -o cleanwin.exe ./cmd/cleanwin

# Targeted bloat scan (parallel Win32, read-only)
.\cleanwin.exe scan --quick

# Full-drive parallel Win32 scan (read-only; flags work before or after path)
.\cleanwin.exe scan C:\ --top 15

# Build a persistent drive index once, then search/analyze near-instantly
.\cleanwin.exe index build C:\
.\cleanwin.exe index status C:\

# Installed apps: Windows Reported vs Actual on-disk usage (+ optional MSIX)
.\cleanwin.exe apps --top 25
.\cleanwin.exe apps --msix --sort diff

# Dev project bloat & tidy reports (read-only)
.\cleanwin.exe projects C:\ --older-than 14
.\cleanwin.exe tidy C:\Users

# Fast file manager commands
.\cleanwin.exe search "ollama" C:\Users
.\cleanwin.exe categories C:\
.\cleanwin.exe dupes C:\Users --min-size 10MB
.\cleanwin.exe cp D:\src D:\dst --workers 16 --verify
.\cleanwin.exe cp D:\src D:\dst --engine robocopy --workers 16
.\cleanwin.exe mv D:\old D:\new
.\cleanwin.exe gui   # or double-click cleanwin-transfer.exe (no console window)

# Preview safe cleanup (dry-run)
.\cleanwin.exe clean --tier safe

# Execute safe cleanup (writes JSON audit log to %LOCALAPPDATA%\cleanwin\logs)
.\cleanwin.exe clean --tier safe --apply

# Send to Recycle Bin instead of permanent delete
.\cleanwin.exe clean --tier safe --recycle --apply

# List all built-in rules
.\cleanwin.exe rules list
```

Every command supports `--json` for scripting and future UI integration.

## Architecture

- `cmd/cleanwin/` — thin CLI entry point
- `internal/scanner/` — `Scanner` interface, flat parent-indexed `Tree`, parallel `FindFirstFileExW` backend (`walk_win.go`), and elevated NTFS `$MFT` backend slot (`mft_win.go`, phase 2)
- `internal/rules/` — embedded `rules.json` catalog (`go:embed`), optional JSON override merge (`--rules`), env expansion, age/process guards, scoped npm-orphan matcher
- `internal/analyzer/` — top directories, largest files, and extension rollups
- `internal/apps/` — Registry Uninstall reader (`HKLM`/`WOW6432Node`/`HKCU`) + in-memory `Tree` correlation for actual per-app disk usage
- `internal/fileops/` — fast in-memory `search`, mutually exclusive `categories`, 3-stage `dupes`, and parallel Win32 `cp`/`mv` engine
- `internal/cleaner/` — dry-run planner, hardcoded OS/user-folder denylist, `EvalSymlinks` parent junction check, locked-file skipping, Recycle Bin (`SHFileOperationW`), JSON audit log
- `internal/report/` — human text formatter and JSON serializer

See [docs/core-engine-design.md](docs/core-engine-design.md) for full design notes.

## Development

```powershell
go test ./...
go build -trimpath -ldflags="-s -w" -o cleanwin.exe ./cmd/cleanwin
```

## License

MIT
