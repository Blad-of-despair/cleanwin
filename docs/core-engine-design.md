# Core Engine Design Doc — Windows Disk Analyzer & Safe-Cleaner

> **Status:** Draft for approval (pre-scaffold)  
> **Target:** Single static Windows `.exe` built in Go (no CGO, minimal deps)

## 1. Goals, Non-Goals & Anti-Goals

**Goals**
- Scan Windows drives far faster than Windows Settings (target: full `C:` scan in a few seconds on NVMe via parallel Win32 APIs, and sub-second when elevated via NTFS `$MFT`).
- Separate safe-to-delete cache/temp bloat from active user/project data using explicit, auditable rules and safety tiers.
- Ship as a single zero-bloat `.exe` (`-ldflags="-s -w"`, ~4–7 MB) with a decoupled core engine so a future GUI/TUI wraps it directly.
- Default to **read-only / dry-run** everywhere; destructive actions require explicit opt-in.

**Non-Goals (v1)**
- GUI / system tray (comes after the CLI engine is proven on `C:`).
- Registry cleaning, driver pruning, or Windows Update/WinSxS mutation.
- Background daemons or scheduled auto-deletion.

**Anti-Goals (would count as failure)**
- Deleting active project files, uncommitted work, or files currently open/in use.
- Following directory junctions/symlinks out of a cache folder into user data.
- Reporting cloud-only OneDrive placeholders as local reclaimable disk space.

---

## 2. Approaches Considered

| Area | Options Considered | Chosen Approach & Why |
|---|---|---|
| **Scanning Engine** | 1. `filepath.WalkDir` (stdlib)<br>2. `FSCTL_ENUM_USN_DATA` only<br>3. Parallel `FindFirstFileExW` + elevated raw `$MFT` | **Option 3 (dual-backend behind `Scanner` interface).** `WalkDir` is too slow and single-threaded. `FSCTL_ENUM_USN_DATA` lacks file sizes (so you still pay per-file syscalls). Parallel `FindFirstFileExW` works *non-elevated* on any filesystem and is fast enough for v1; raw `$MFT` adds sub-second elevated NTFS scanning as slice 2. |
| **Rule Storage** | 1. Hardcoded Go structs<br>2. External YAML config required<br>3. Embedded JSON via `go:embed` + optional user override file | **Option 3.** Zero extra parser deps (`encoding/json` is stdlib), zero external files needed for the single `.exe`, still readable and contribution-friendly for open-source PRs. |
| **UI Decoupling** | 1. CLI logic mixed with scanning<br>2. Core library (`internal/engine`) returning structured types + CLI rendering them | **Option 2.** CLI text table and `--json` output both consume the same result structs; a future Wails/Fyne/TUI frontend calls the same package. |

---

## 3. Architecture & Package Layout

```text
<repo>/
├── cmd/cleanwin/          # Thin CLI entry point (flags, exit codes, rendering)
├── internal/
│   ├── scanner/           # Scanner interface, tree arena, Win32 backends
│   │   ├── scanner.go     # Types: Node, ScanStats, ScanOptions, Scanner
│   │   ├── walk_win.go    # Non-elevated parallel FindFirstFileExW backend
│   │   └── mft_win.go     # Elevated raw NTFS $MFT backend (phase 2)
│   ├── rules/             # Embedded rule catalog, schema, matcher, safety guards
│   │   ├── rules.json     # Built-in curated rules (go:embed)
│   │   ├── matcher.go     # Path expansion, glob matching, age/lock checks
│   │   └── types.go       # Tier, Rule, Finding
│   ├── cleaner/           # Safe execution engine (re-verify, dry-run, delete, audit log)
│   ├── analyzer/          # General disk-usage rollup (top dirs, extensions, largest files)
│   └── report/            # Human table renderer & JSON serializer
├── go.mod                 # Only stdlib + golang.org/x/sys/windows (+ minimal CLI flag helper if needed)
└── docs/
```

**Memory & Data Design**
- Represent scanned entries in a flat, parent-indexed slice (`[]Node` with `uint32` parent index) rather than heap-allocated pointer trees to minimize GC pressure across 1M+ files.
- Track deduplication keys (`VolumeSerial` + `FileIndex` / MFT record ID) on hardlinked files so WinSxS/pnpm-style hardlinks aren't double-counted.

---

## 4. Scanning Strategy

All backends implement one interface:

```go
type Scanner interface {
    Name() string
    Scan(ctx context.Context, root string, opts ScanOptions, onProgress func(ScanStats)) (*Tree, error)
}
```

### Mode A: Quick Bloat Scan (`scan --quick`)
Evaluates only the roots declared by enabled rules (e.g., `%LOCALAPPDATA%`, `%APPDATA%`, targeted `node_modules` locations). Completes in **< 1 second** without walking the whole drive.

### Mode B: Parallel Win32 Walk (Default Full Scan — Non-Elevated)
- Uses `FindFirstFileExW` with `FindExInfoBasic` and `FIND_FIRST_EX_LARGE_FETCH` via `golang.org/x/sys/windows`.
- Bounded worker pool (`runtime.GOMAXPROCS(0) * 2` tuned for NVMe queue depth; lower automatically if rotational drive detected).
- **Guards:**
  - Never follow reparse points / symlinks / junctions (`FILE_ATTRIBUTE_REPARSE_POINT`).
  - Detect cloud placeholders (`FILE_ATTRIBUTE_RECALL_ON_DATA_ACCESS` / `FILE_ATTRIBUTE_OFFLINE`) and count allocated on-disk size (`0` when dehydrated) rather than logical size.
  - Record access-denied directories cleanly without failing the scan.

### Mode C: Raw NTFS `$MFT` Backend (Elevated Fast Path — Phase 2)
- Enabled automatically when running elevated on an NTFS volume (with `--backend=mft|walk|auto`).
- Opens `\\.\<drive>:` read-only, queries `FSCTL_GET_NTFS_VOLUME_DATA`, reads `$MFT` data runs sequentially, decodes resident/non-resident `$DATA` attributes (handling fixup arrays and attribute lists), and reconstructs the directory tree in memory.
- Falls back cleanly to Mode B if not elevated, non-NTFS, or volume read fails.

---

## 5. Rule & Safety-Tier Model

### Safety Tiers

| Tier | ID | Meaning | Default Selection in `clean` |
|---|---|---|---|
| **0 — Safe** | `safe` | Disposable leftovers: crash dumps, cached extension installers, stale temp files, orphaned staging dirs. No noticeable downside. | Opt-in via `--tier safe` (suggested first) |
| **1 — Cache** | `cache` | Re-downloadable tool/package caches. Safe to delete, but next build/run may re-fetch data. | Explicit `--tier safe,cache` or `--rule <id>` |
| **2 — Review** | `review` | Large app-managed payloads, VMs, or runtime bundles. Can break offline/active state or trigger multi-GB downloads. | Never bulk-selected; requires `--rule <id>` |
| **Protected** | `protected` | System dirs, user documents, source repositories, locked/in-use files, active executables. | Hard-blocked by engine |

### Rule Schema (`rules.json`)

```json
{
  "id": "npm-orphaned-temp",
  "name": "Orphaned npm staging folders",
  "tier": "safe",
  "scope": "glob",
  "patterns": [
    "%APPDATA%\\npm\\node_modules\\**\\.*.????????",
    "%ProgramFiles%\\nodejs\\node_modules\\**\\.*.????????"
  ],
  "match_type": "dir",
  "min_age_hours": 24,
  "action": "remove_dir",
  "rebuild_note": "Left behind by interrupted npm install/update commands.",
  "process_guard": ["node.exe"],
  "enabled_by_default": true
}
```

### How Your Real PC Examples Map

| Your Example | Size | Assigned Rule ID | Tier | Guard Notes |
|---|---:|---|---|---|
| `AppData\Local\CrashDumps` | 302 MB | `windows-crash-dumps` | `safe` | `remove_contents` |
| `AppData\Roaming\Code\CachedExtensionVSIXs` | 2.16 GB | `vscode-cached-vsix` | `safe` | Installed extensions untouched |
| `AppData\Local\Temp` | 956 MB | `user-temp` | `safe` | Skip files modified < 24h & locked files |
| `@anthropic-ai\.claude-code-RGUjEX2p` | 313 MB | `npm-orphaned-temp` | `safe` | Dot-prefixed + 8-char suffix + >24h old + verify sibling package exists |
| `AppData\Local\npm-cache` | 16.68 GB | `npm-cache` | `cache` | Re-fetches on cache miss; suggest `npm cache clean --force` as alt |
| `AppData\Local\ms-playwright` | 977 MB | `playwright-browsers` | `cache` | Re-downloads via `playwright install` |
| `AppData\Local\Claude-3p\vm_bundles` | 10.63 GB | `claude-vm-bundles` | `review` | Guard `Claude.exe` not running; warn before removing |

---

## 6. Safe Deletion Pipeline

1. **Dry-run by default** (`clean` prints the plan and exits `0`; `--apply` performs deletion).
2. **Pre-flight re-verification** immediately before each item is removed:
   - Re-check canonical absolute path is still inside the matched rule's allowed root.
   - Re-check it is not a reparse point / junction escaping the root.
   - Re-check age guard and optional running-process guard.
3. **Graceful per-file skipping**: locked files (`ERROR_SHARING_VIOLATION` / `ERROR_ACCESS_DENIED`) are skipped and counted, never fatal.
4. **Audit log**: write a compact JSON log of every deleted/skipped item + bytes freed to `%LOCALAPPDATA%\<app>\logs\`.

---

## 7. CLI Commands & Output Mockup

```text
cleanwin scan [C:\]              # Fast full-drive breakdown + rule matches (read-only)
cleanwin scan --quick            # Rule-targeted bloat scan (< 1s)
cleanwin clean --tier safe       # Dry-run plan for Tier 0 rules
cleanwin clean --tier safe --apply
cleanwin clean --rule npm-cache --apply
cleanwin rules list              # Show built-in rules, tiers, and guards
```

*(All commands support `--json` for scripting and future UI integration.)*

```text
> cleanwin scan --quick

Scan completed in 0.42s (backend: targeted-win32)

TIER 0 — SAFE TO DELETE (3.73 GB reclaimable, 0 errors)
  [safe]  vscode-cached-vsix     2.16 GB   %APPDATA%\Code\CachedExtensionVSIXs
  [safe]  user-temp              0.96 GB   %LOCALAPPDATA%\Temp  (skipped 124 MB < 24h/locked)
  [safe]  npm-orphaned-temp      0.31 GB   ...\@anthropic-ai\.claude-code-RGUjEX2p
  [safe]  windows-crash-dumps    0.30 GB   %LOCALAPPDATA%\CrashDumps

TIER 1 — RE-DOWNLOADABLE CACHE (17.66 GB)
  [cache] npm-cache             16.68 GB   %LOCALAPPDATA%\npm-cache
  [cache] playwright-browsers    0.98 GB   %LOCALAPPDATA%\ms-playwright

TIER 2 — REVIEW REQUIRED (0 B found)
  [review] claude-vm-bundles        0 B    %LOCALAPPDATA%\Claude-3p\vm_bundles

Summary: 3.73 GB safe | 17.66 GB cache | 0 B review
Next:    cleanwin clean --tier safe          (preview)
         cleanwin clean --tier safe --apply  (delete)
```

---

## 8. Minor Calls Made (Easy to Override)

- **Zero-dependency embedded JSON** (`rules.json`) instead of YAML to keep the binary smaller and dependency-free.
- **No `cobra` dependency in v1** (stdlib `flag` subcommands keep the `.exe` lean and fast to compile).
- **Phase order:** Ship parallel `FindFirstFileExW` + rule engine + CLI first and validate against your `C:` drive, then add the elevated raw `$MFT` backend in phase 2 behind the existing `Scanner` interface.
- **Build target:** `go build -trimpath -ldflags="-s -w"` with `CGO_ENABLED=0`.

## 9. Open Decisions Before Scaffolding

1. **Project name & folder:** Working placeholder is `cleanwin` in `C:\Users\Kuldeep\.gemini\antigravity\scratch\cleanwin` — prefer a different name or path?
2. **Deletion default:** Permanent delete (`os.RemoveAll`) by default, or send to **Recycle Bin** by default (with `--permanent` flag)?
3. **Go installation:** Want me to check/install Go via `winget` (`winget install GoLang.Go`) right after you approve the doc?
