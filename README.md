# cleanwin

Fast, open-source Windows disk analyzer, safe-cleaner, installed-app storage auditor, file indexer, and multi-threaded file transfer engine written in Go.

Ships as zero-bloat single `.exe` binaries (`CGO_ENABLED=0`, minimal dependency: `golang.org/x/sys/windows` only):

| Binary | Size | Purpose |
|---|---:|---|
| `cleanwin.exe` | **3.94 MB** (`4,132,864` bytes) | Full core engine & CLI (`scan`, `index`, `apps`, `projects`, `tidy`, `search`, `categories`, `dupes`, `cp`, `mv`, `clean`, `gui`) |
| `cleanwin-transfer.exe` | **2.49 MB** (`2,607,104` bytes) | Standalone native Win32 file-transfer GUI (`-H=windowsgui`, no console window, drag & drop, zero Electron/WebView2) |

---

## Real-World Benchmarks

All numbers below were measured on the same Windows laptop (`C:` and `D:` are partitions on the same single NVMe drive, `Disk 0`).

### 1. File Copy & Transfer Speed

| Workload | Windows Explorer / Baseline | `cleanwin` | Result |
|---|---:|---:|---|
| **`node_modules` project** (`quest haven`, ~50 MB, many small files) | **> 3 min** (`~180s+`) | **`2.41s`** cold / **`1.99s`** repeat (`16` workers) | **~75–90× faster** |
| **Mixed Downloads** (`D:\download`, `9,677` files, `3.62 GB`: `9,606` `< 4 MB` + `71` `≥ 4 MB`) | `robocopy /MT:16`: **`8.99s`** cold / **`7.56s`** warm | **`10.17s`** (`365 MB/s`, streaming `FindFirstFileExW` + `CopyFileExW`) | **2.2× faster** than v1 (`22.47s` / `185 MB/s`) |
| **Large ISO/archive folder** (`D:\bootablee`, `56` files, `4.55 GB`, 89% in two ~2 GB files) | `cleanwin` v1 (`io.CopyBuffer`): **`7.11s`** (`655 MB/s`) | **`3.78s`** (`1.20 GB/s`, kernel `CopyFileExW`) | **1.88× faster** |
| **Single `D:\download` with `32` workers** (oversaturates single shared NVMe) | — | **`18.93s`** (`196 MB/s`) | Confirms `8–16` worker cap is optimal on a single NVMe |

> `cleanwin` also includes an optional **`--engine robocopy`** mode (and **Robocopy MT** dropdown in `cleanwin-transfer.exe`) for peak bulk throughput on huge mixed folders when you don't need live mid-file byte progress, `Auto-rename`, or SHA-256 `--verify`.

#### Large-File Win32 API Micro-Benchmarks (Cold vs Warm)

**2.01 GB file (`D:\` → `C:\`):**

| Strategy | Time | Throughput |
|---|---:|---:|
| `CopyFileExW` (buffered, **COLD** first run) | **`1.69s`** | **`1,193.7 MB/s`** |
| `sync io.CopyBuffer` (`4 MB`, warm) | `2.56s` | `786.4 MB/s` |
| `CopyFileExW` (buffered, warm) | **`1.08s`** | **`1,871.2 MB/s`** |
| `CopyFileExW` (`NO_BUFFERING`, warm) | `1.89s` | `1,063.9 MB/s` |

**2.14 GB file (`D:\` → `C:\`, initial API sweep):**

| Strategy | Time | Throughput |
|---|---:|---:|
| `sync io.CopyBuffer` (`4 MB`, cold) | `5.10s` | `420.1 MB/s` |
| `double-buf async` (`3 × 8 MB`, warm) | `1.52s` | `1,407.1 MB/s` |
| `CopyFileExW` (buffered, warm) | **`1.33s`** | **`1,615.4 MB/s`** |
| `CopyFile2` (buffered, warm) | `1.80s` | `1,190.8 MB/s` |
| `CopyFileExW` (`NO_BUFFERING`, warm) | `2.31s` | `926.4 MB/s` |
| `CopyFile2` (`NO_BUFFERING`, warm) | `2.30s` | `932.0 MB/s` |

### 2. Drive Scanning, Indexing & Search Speed

| Operation | Dataset | Time | Notes |
|---|---|---:|---|
| `cleanwin scan --quick` (before parallel `MeasureDir`) | Built-in bloat rules | `6.28s` | Single-threaded rule walk |
| `cleanwin scan --quick` (after parallel `MeasureDir`) | Built-in bloat rules + 2 extra Tier 2 rules | **`2.18s`** | **2.9× faster** |
| `cleanwin scan C:\` (non-elevated `parallel-win32`, cold) | `940,023` files, `185,387` dirs (`157 GB`) | **`23.08s`** | `250` protected/denied dirs skipped cleanly |
| `cleanwin apps` (full `C:\` scan + Registry + correlation, warm) | `81` installed apps | **`8.72s`** | Single in-memory pass, no re-walking disk |
| `cleanwin index build D:\` | `257,377` files, `22,828` dirs | **`2.8s`** | Saved compact binary `.cwi` index |
| `cleanwin search "ollama" D:\` (cached index) | `257,377` files | **`85.5ms`** | Searches full flat array in memory |
| `cleanwin projects D:\` (cached index) | `257,377` files | Instant | Found **`2.94 GB`** total (**`2.77 GB`** stale ≥ 14d, up to `249` days old) |

---

## Disk Cleanup Comparison: Windows Settings vs `cleanwin`

Windows Settings → Storage focuses on basic OS temp buckets and misses almost all developer caches, orphaned staging folders, and large app-managed AI/browser payloads. On the same real `C:\` drive, `cleanwin` separated **~35.0 GB** into explicit safety tiers *(an additional `10.63 GB` Claude Desktop VM bundle had already been cleaned prior to the final scan)*:

### Tier 0 — Safe to Delete (`4.26 GB` reclaimable)

| Rule ID | Location | Size | Windows Settings |
|---|---|---:|---|
| `vscode-cached-vsix` | `%APPDATA%\Code\CachedExtensionVSIXs` | **2.16 GB** | Missed |
| `user-temp` | `%LOCALAPPDATA%\Temp` *(skips `184 KB` recent `<24h`/locked)* | **956 MB** | Partial (no age/lock audit) |
| `npm-orphaned-temp` | `%APPDATA%\npm\node_modules\@opencode\.cli-A5pbNA7D` | **531 MB** | Missed |
| `npm-orphaned-temp` | `%APPDATA%\npm\node_modules\@anthropic-ai\.claude-code-RGUjEX2p` | **313 MB** | Missed |
| `windows-crash-dumps` | `%LOCALAPPDATA%\CrashDumps` | **334 MB** | Included inconsistently |
| `vscode-cached-data` | `%APPDATA%\Code\CachedData` | **24.8 MB** | Missed |

### Tier 1 — Re-downloadable Cache (`18.7 GB` reclaimable)

| Rule ID | Location | Size | Windows Settings |
|---|---|---:|---|
| `npm-cache` | `%LOCALAPPDATA%\npm-cache` | **16.7 GB** | Missed |
| `playwright-browsers` | `%LOCALAPPDATA%\ms-playwright` | **977 MB** | Missed |
| `puppeteer-cache` | `%USERPROFILE%\.cache\puppeteer` | **680 MB** | Missed |
| `pnpm-cache` | `%LOCALAPPDATA%\pnpm-cache` | **296 MB** | Missed |
| `go-build-cache` | `%LOCALAPPDATA%\go-build` | **135 MB** | Missed |

### Tier 2 — Review Required (`12.0 GB`, never bulk-cleaned)

| Rule ID | Location | Size | Windows Settings |
|---|---|---:|---|
| `ollama-models` | `%USERPROFILE%\.ollama\models\blobs` | **8.00 GB** | Missed |
| `chrome-optguide-model` | `%LOCALAPPDATA%\Google\Chrome\User Data\OptGuideOnDeviceModel` | **3.98 GB** | Missed |

### Extra Large Items Surfaced by Full `C:\` Scan (Not Auto-Cleaned)

- **Android emulator system image:** `2.62 GB` (`%LOCALAPPDATA%\Android\Sdk\system-images\...\system.img`)
- **MongoDB debug symbols (`.pdb`):** `~1.90 GB` (`mongod.pdb` `1.15 GB` + `mongos.pdb` `767 MB`)
- **Windows Installer MSIs:** `1.44 GB` (`2 × 718 MB` in `C:\Windows\Installer\`) — **hard-protected** (needed for uninstall/repair)

---

## Installed App Storage: Windows Reported vs `cleanwin` Actual

Windows Settings reads only the registry's `EstimatedSize` value, which is frequently stale, missing, or blind to `AppData` and dot-folders. Correlating `HKLM` / `WOW6432Node` / `HKCU` Uninstall hives against our scanned `Tree` in memory (`81` apps in **`8.72s`**):

- **Total reported by Windows:** **`19.6 GB`** (`15` apps reported no size at all)
- **Total actual detected by `cleanwin`:** **`83.5 GB`** (**4.3× gap**, deduplicated across shared roots)

| Application | Windows Reported | `cleanwin` Actual | Diff | Breakdown |
|---|---:|---:|---:|---|
| Node.js | `103 MB` | **`22.0 GB`** | `+21.9 GB` | data `22.0 GB` |
| Microsoft Visual Studio Code (User) | `1,009 MB` | **`13.1 GB`** | `+12.1 GB` | prog `1.02 GB` + data `12.0 GB` |
| Ollama version 0.30.6 | `3.00 GB` | **`11.6 GB`** | `+8.64 GB` | prog `3.00 GB` + data `8.64 GB` |
| Google Chrome | `496 MB` | **`5.98 GB`** | `+5.50 GB` | prog `500 MB` + data `5.49 GB` |
| Brave | `564 MB` | **`4.31 GB`** | `+3.76 GB` | prog `1.09 GB` + data `3.23 GB` |
| Microsoft Office Home and Student 2021* | `(none)` | **`4.14 GB`** | `+4.14 GB` | prog `4.14 GB` |
| Microsoft OneNote - en-us* | `(none)` | **`4.14 GB`** | `+4.14 GB` | prog `4.14 GB` |
| Anaconda3 2024.06-1 (Python 3.12.4) | `(none)` | **`4.05 GB`** | `+4.05 GB` | prog `4.05 GB` |
| ChatCut 0.12.27 | `1.54 GB` | **`3.08 GB`** | `+1.54 GB` | prog `1.54 GB` + data `1.54 GB` |
| Microsoft Edge | `3.81 GB` | **`2.94 GB`** | `-891 MB` | prog `2.27 GB` + data `684 MB` |
| CapCut | `(none)` | **`1.83 GB`** | `+1.83 GB` | prog `1.83 GB` |
| MongoDB Compass | `193 MB` | **`1.13 GB`** | `+966 MB` | prog `1.12 GB` + data `11.7 MB` |
| Postman x64 11.99.0 | `141 MB` | **`1.02 GB`** | `+908 MB` | prog `874 MB` + data `175 MB` |
| Canva | `379 MB` | **`948 MB`** | `+569 MB` | prog `379 MB` + data `569 MB` |
| TeraBox | `465 MB` | **`788 MB`** | `+323 MB` | prog `788 MB` |
| Antigravity 2.36.0 | `593 MB` | **`772 MB`** | `+179 MB` | prog `593 MB` + data `179 MB` |
| MySQL Server 8.0 | `547 MB` | **`714 MB`** | `+166 MB` | prog `547 MB` + data `167 MB` |
| FFmpeg | `(none)` | **`664 MB`** | `+664 MB` | prog `664 MB` |
| Smart Connect | `134 MB` | **`522 MB`** | `+387 MB` | prog `522 MB` |
| Zed | `268 MB` | **`518 MB`** | `+250 MB` | prog `518 MB` |

*\*Office and OneNote share `C:\Program Files\Microsoft Office`; shown on both rows and counted only once in the `83.5 GB` grand total.*

---

## Safety Model

- **Dry-run is always the default** — `clean` never deletes anything without `--apply`.
- **Hardcoded OS & user-data denylist** — blocks drive roots, `C:\Windows`, `System32`, `SysWOW64`, `WinSxS`, `Installer`, `Boot`, `Fonts`, `Program Files` roots, `Users`, `%USERPROFILE%`, `Documents`, `Desktop`, `Pictures`, `Videos`, `Music`, `Downloads`, `OneDrive`, `.ssh`, and `.gnupg`, even if a custom `--rules` override tries to target them.
- **Symlink / junction containment** — refuses symlink/junction targets and verifies `filepath.EvalSymlinks` on parent paths.
- **Explicit safety tiers** — `safe` (disposable leftovers), `cache` (re-downloadable), `review` (explicit `--rule <id>` only, with process guards like `Claude.exe`, `ollama.exe`, `chrome.exe`), and `protected`.
- **Sibling-package verification** — `npm-orphaned-temp` confirms the real package directory exists alongside `.pkg-<8char>` staging folders before matching.
- **Locked-file skipping & audit log** — skips in-use/recent files cleanly, supports `--recycle` (Windows Recycle Bin), and writes a JSON audit log to `%LOCALAPPDATA%\cleanwin\logs\`.

---

## Architecture

- `cmd/cleanwin/` — thin CLI entry point (`scan`, `index`, `apps`, `projects`, `tidy`, `search`, `categories`, `dupes`, `cp`, `mv`, `clean`, `rules`, `gui`)
- `cmd/cleanwin-transfer/` — standalone `-H=windowsgui` launcher for the native Win32 transfer GUI
- `internal/scanner/` — `Scanner` interface, flat parent-indexed `Tree`, parallel `FindFirstFileExW` backend (`walk_win.go`), parallel `MeasureDir`, and elevated raw NTFS `$MFT` parser (`mft_win.go`)
- `internal/index/` — compact binary `.cwi` snapshot format for fast index reuse
- `internal/rules/` — embedded `rules.json` catalog (`go:embed`), custom override loader, env expansion, age/process/sibling guards
- `internal/cleaner/` — dry-run planner, hardcoded denylist (`protect_win.go`), `EvalSymlinks` check, Recycle Bin (`SHFileOperationW`), JSON audit log
- `internal/apps/` — Registry Uninstall hives (`HKLM`/`WOW6432Node`/`HKCU`), optional MSIX/Appx packages, in-memory `Tree` correlation
- `internal/fileops/` — `search`, mutually exclusive `categories`, 3-stage `dupes`, `projects` bloat hunter, `tidy` empty-dir & pure-Go `.lnk` sweeper, streaming `CopyFileExW` transfer engine, optional `robocopy /MT` backend
- `internal/analyzer/` — top directories, largest files, and extension rollups
- `internal/report/` — human tables & `--json` output for future UI integration
- `internal/ui/` — pure native Win32 fast transfer window (`transfer_win.go`)

See [docs/core-engine-design.md](docs/core-engine-design.md) for the initial core-engine design doc.

## License

MIT
