<div align="center">

<img src="assets/cleanwin-icon.png" alt="CleanWin logo" width="96" height="96" />

<h1>cleanwin</h1>

<p><strong>Windows should feel fast. CleanWin fixes the parts that don't.</strong></p>

<p><em>Copy files in seconds instead of minutes, find anything instantly without freezing your PC,<br />and reclaim tens of gigabytes that Windows Disk Cleanup hides from you.</em></p>

<p>
  <img src="https://img.shields.io/badge/Platform-Windows%2010%20%2F%2011-00B0DE?style=for-the-badge&labelColor=182028" alt="Platform: Windows 10/11" />
  <img src="https://img.shields.io/badge/Built%20with-Go-00CAA6?style=for-the-badge&labelColor=182028" alt="Built with Go" />
  <img src="https://img.shields.io/badge/Safety-Dry--Run%20Default-10AF70?style=for-the-badge&labelColor=182028" alt="Safety: Dry-run default" />
  <img src="https://img.shields.io/badge/License-MIT-00B0DE?style=for-the-badge&labelColor=182028" alt="License: MIT" />
</p>

<p>
  <a href="#the-everyday-problems"><b>Problems Solved</b></a> •
  <a href="#real-speed-results"><b>Speed Results</b></a> •
  <a href="#disk-cleanup-vs-windows"><b>Cleanup vs Windows</b></a> •
  <a href="#what-apps-actually-use"><b>True App Sizes</b></a> •
  <a href="#desktop-explorer"><b>Desktop App</b></a> •
  <a href="#built-in-safety"><b>Safety</b></a>
</p>

</div>

<hr />

<p align="center">
  <img src="assets/screenshots/01-this-pc.png" alt="CleanWin Explorer — This PC home view showing drives, disconnected network share, portable locations, and storage health" width="900" />
  <br />
  <sub><em>This PC in CleanWin Explorer — instant drive status, search index counts, portable/network locations, and one-click storage health.</em></sub>
</p>

> [!IMPORTANT]
> **Nothing gets deleted by accident.** Automatic cleanup always runs in **dry-run preview mode** first, and deletes go to your Recycle Bin with an audit log.

## The Everyday Problems

If you use Windows every day, you already know these frustrations:

| What goes wrong on Windows | How CleanWin fixes it |
|:---|:---|
| **Copying a project folder takes forever.** Moving `node_modules` or thousands of small files in File Explorer stalls for minutes. | Multi-threaded transfer engine copies the same ~50 MB project in **~2 seconds** instead of over **3 minutes** (~75–90× faster). |
| **USB drives crawl when blasted with parallel writes.** Generic "fast copy" tools hammer flash sticks with too many threads. | CleanWin detects the drive type and filesystem automatically — **16 parallel writers** on NVMe SSDs, **1 clean sequential writer** on removable USB/FAT32 sticks. |
| **Searching a drive feels painfully slow — or misses new files.** Full-drive indexing wastes time scanning `System32` and `Program Files`. | **Smart startup indexing** indexes your personal folders (`Desktop`, `Documents`, `Downloads`, `Pictures`, `Videos`, `Music`) and data drives like `D:\` while skipping OS clutter and dev noise. Open a folder like `D:\Photos` or `C:\Program Files`, and the search bar automatically scopes to **that folder only**. |
| **Your `C:\` drive is full, yet Disk Cleanup says "120 MB."** Windows ignores npm, VS Code, browser automation, crash dumps, and AI model caches. | Found **35.0 GB** of real clutter sorted into **Safe**, **Re-downloadable Cache**, and **Review** tiers on the exact same PC. |
| **Installed Apps lies about storage.** Windows Settings only reads a stale registry number and ignores `AppData`. | Correlated **81 installed apps** on disk: Windows reported **19.6 GB**, actual usage was **83.5 GB** (**4.3× gap**). |

## What You Get

CleanWin ships as three lightweight, single-file Windows executables — no Electron bloat, no heavy background daemon slowing down your PC.

<div align="center">

| App | Size | Best for |
|:---|---:|:---|
| **`cleanwin-explorer.exe`** | **12.14 MB** | Everyday Windows file manager with tabs, real thumbnails, smart/folder-scoped search, USB-safe transfers, phone browsing, cleanup, and storage tools (WebView2) |
| **`cleanwin-transfer.exe`** | **2.49 MB** | Tiny drag-and-drop fast file copy/move window (native Win32, no WebView2 needed) |
| **`cleanwin.exe`** | **3.94 MB** | Command-line engine for automation, scripting, bulk audits, and dry-run cleanups |

</div>

---

## Real Speed Results

All numbers below were measured on the same Windows laptop (`C:` and `D:` are partitions on one NVMe SSD).

### Faster File Transfers

<p align="center">
  <img src="assets/screenshots/05-fast-transfer.png" alt="CleanWin Fast Transfer copying 193 files (2.11 GB) at 1.11 GB/s in 1.90s" width="600" />
  <br />
  <sub><em>Standalone <code>cleanwin-transfer.exe</code> (2.49 MB): 193 files (2.11 GB) copied at <strong>1.11 GB/s in 1.90s</strong>.</em></sub>
</p>

| Real-world task | Windows Explorer / v1 | CleanWin | Speedup |
|:---|---:|---:|:---|
| `node_modules` project (~50 MB, many small files) | Explorer: **over 3 min** | **2.41 s** cold / **1.99 s** repeat | **~75–90× faster** |
| Large ISO & archive folder (56 files, 4.55 GB) | v1: 7.11 s (655 MB/s) | **3.78 s** (1.20 GB/s) | **1.88× faster** |
| Mixed downloads folder (9,677 files, 3.62 GB) | v1: 22.47 s (185 MB/s) | **10.17 s** (365 MB/s) | **2.2× faster** |

### Drive-Aware Transfer Tuning (No More USB Slowdowns)

Not every drive likes the same number of parallel writers. CleanWin checks your source and destination before copying starts:

| Destination / Media | Strategy | Why |
|:---|:---|:---|
| **NVMe / Fixed SSD (NTFS)** | **8–16 small / 4 large** parallel | Saturates modern SSD queues cleanly |
| **Network Share (SMB)** | **4 small / 2 large** | Balances latency without flooding the link |
| **exFAT Drive** | **2 small / 1 large** | Respects lighter filesystem locking |
| **Removable USB / FAT32** | **1 sequential writer** | Stops flash-controller erase-block & FAT32 lock thrashing |

> [!NOTE]
> **Honest expectations:** Sequential writes eliminate the ~2 MB/s collapse caused by parallel thrashing on USB 2.0 flash sticks (like a SanDisk Cruzer Blade), letting the drive run at its real hardware ceiling (~5–12 MB/s sustained) — never NVMe speeds.
>
> For huge bulk NVMe copies where you don't need live mid-file progress, auto-rename, or checksum verification, switching the dropdown to **Robocopy MT** is even slightly faster on mixed downloads (**8.99 s** cold / **7.56 s** warm). Raising Win32 workers to 32 on a single NVMe slowed that folder to 18.93 s, so 8–16 is the sweet spot.

### Faster Scanning, Indexing & Search

| Action | Dataset | Time |
|:---|:---|---:|
| Quick bloat check (`scan --quick`) | Built-in safety rules | **2.18 s** (down from 6.28 s) |
| Full `C:\` scan (non-elevated, cold) | 940,023 files, 185,387 folders (157 GB) | **23.08 s** |
| True installed app audit (`apps`) | 81 apps correlated with disk | **8.72 s** |
| Build search index for `D:\` | 257,377 files, 22,828 folders | **2.8 s** |
| Search cached index (`"ollama"` on `D:\`) | 257,377 files | **85.5 ms** |
| Find stale project bloat (`projects D:\`) | 257,377 files (cached) | **Instant** (2.94 GB found) |

<details>
<summary><b>Large-file Win32 transfer micro-benchmarks</b></summary>
<br />

**2.01 GB single file (`D:\` → `C:\`)**

| Strategy | Time | Throughput |
|:---|---:|---:|
| `CopyFileExW`, buffered, cold | **1.69 s** | **1,193.7 MB/s** |
| `CopyFileExW`, buffered, warm | **1.08 s** | **1,871.2 MB/s** |
| `io.CopyBuffer`, 4 MB, warm | 2.56 s | 786.4 MB/s |
| `CopyFileExW`, `NO_BUFFERING`, warm | 1.89 s | 1,063.9 MB/s |

**2.14 GB single file (`D:\` → `C:\`, initial sweep)**

| Strategy | Time | Throughput |
|:---|---:|---:|
| `CopyFileExW`, buffered, warm | **1.33 s** | **1,615.4 MB/s** |
| Double-buffer async, 3 × 8 MB, warm | 1.52 s | 1,407.1 MB/s |
| `CopyFile2`, buffered, warm | 1.80 s | 1,190.8 MB/s |
| `CopyFileExW`, `NO_BUFFERING`, warm | 2.31 s | 926.4 MB/s |
| `io.CopyBuffer`, 4 MB, cold | 5.10 s | 420.1 MB/s |

</details>

---

## Disk Cleanup vs Windows

Windows Settings mostly looks at basic OS temp folders and misses developer caches, leftover staging folders, crash dumps, and giant local AI/browser models. On the same `C:\` drive, CleanWin categorized **~35.0 GB** by safety level (after a 10.63 GB Claude Desktop VM bundle had already been removed).

<p align="center">
  <img src="assets/screenshots/06-cleanup-tiers.png" alt="CleanWin Clean Up view scanned in 0.89s showing Tier 0 safe, Tier 1 cache (17.3 GB), and Tier 2 review (12.7 GB)" width="880" />
  <br />
  <sub><em>Scanned in <strong>0.89s</strong> — clear Safe / Cache / Review tiers with Recycle Bin option before deleting a single byte.</em></sub>
</p>

<div align="center">

| Safety Tier | What it means | Space found |
|:---|:---|---:|
| **Tier 0 — Safe** | Disposable leftovers nobody needs | **4.26 GB** |
| **Tier 1 — Cache** | Re-downloadable caches (safe to clear if short on space) | **18.7 GB** |
| **Tier 2 — Review** | Personal/model data — never bulk-deleted automatically | **12.0 GB** |

</div>

<details>
<summary><b>Tier 0: Safe to delete (4.26 GB)</b></summary>
<br />

| Rule | Location | Found | Windows Settings |
|:---|:---|---:|:---|
| `vscode-cached-vsix` | `%APPDATA%\Code\CachedExtensionVSIXs` | **2.16 GB** | Missed |
| `user-temp` | `%LOCALAPPDATA%\Temp` (skips recent/locked) | **956 MB** | Partial |
| `npm-orphaned-temp` | `@opencode\.cli-*` staging leftover | **531 MB** | Missed |
| `npm-orphaned-temp` | `@anthropic-ai\.claude-code-*` staging leftover | **313 MB** | Missed |
| `windows-crash-dumps` | `%LOCALAPPDATA%\CrashDumps` | **334 MB** | Inconsistent |
| `vscode-cached-data` | `%APPDATA%\Code\CachedData` | **24.8 MB** | Missed |

</details>

<details>
<summary><b>Tier 1: Re-downloadable caches (18.7 GB)</b></summary>
<br />

| Rule | Location | Found | Windows Settings |
|:---|:---|---:|:---|
| `npm-cache` | `%LOCALAPPDATA%\npm-cache` | **16.7 GB** | Missed |
| `playwright-browsers` | `%LOCALAPPDATA%\ms-playwright` | **977 MB** | Missed |
| `puppeteer-cache` | `%USERPROFILE%\.cache\puppeteer` | **680 MB** | Missed |
| `pnpm-cache` | `%LOCALAPPDATA%\pnpm-cache` | **296 MB** | Missed |
| `go-build-cache` | `%LOCALAPPDATA%\go-build` | **135 MB** | Missed |

</details>

<details>
<summary><b>Tier 2: Review required (12.0 GB)</b></summary>
<br />

| Rule | Location | Found | Windows Settings |
|:---|:---|---:|:---|
| `ollama-models` | `%USERPROFILE%\.ollama\models\blobs` | **8.00 GB** | Missed |
| `chrome-optguide-model` | Chrome `OptGuideOnDeviceModel` | **3.98 GB** | Missed |

</details>

<details>
<summary><b>Other large items surfaced (never auto-cleaned)</b></summary>
<br />

| Item | Size |
|:---|---:|
| Android emulator system image (`system.img`) | 2.62 GB |
| MongoDB debug symbols (`mongod.pdb`, `mongos.pdb`) | ~1.90 GB |
| Windows Installer MSIs (hard-protected for repair/uninstall) | 1.44 GB |

</details>

---

## What Apps *Actually* Use

Windows Settings trusts a single registry estimate (`EstimatedSize`) that is frequently outdated, missing, or completely blind to `AppData`. CleanWin scans the real files on disk and matches them to each installed app.

<p align="center">
  <img src="assets/screenshots/07-apps-audit.png" alt="CleanWin Installed Apps audit in Light mode showing 19.6 GB reported by Windows vs 81.3 GB actual across 180 apps" width="880" />
  <br />
  <sub><em>Light theme — <strong>180 apps audited</strong> (including Store/MSIX): 19.6 GB reported by Windows vs <strong>81.3 GB actual</strong>.</em></sub>
</p>

<div align="center">

| Apps audited | Windows reported | CleanWin measured | Gap |
|:---:|:---:|:---:|:---:|
| **81** (15 showed no size) | **19.6 GB** | **83.5 GB** | **4.3×** |

</div>

| Application | Windows says | Really using | Hidden gap |
|:---|---:|---:|---:|
| Node.js | 103 MB | **22.0 GB** | +21.9 GB |
| Visual Studio Code (User) | 1,009 MB | **13.1 GB** | +12.1 GB |
| Ollama | 3.00 GB | **11.6 GB** | +8.64 GB |
| Google Chrome | 496 MB | **5.98 GB** | +5.50 GB |
| Brave | 564 MB | **4.31 GB** | +3.76 GB |

<details>
<summary><b>Show 15 more applications</b></summary>
<br />

| Application | Windows says | Really using | Difference |
|:---|---:|---:|---:|
| Microsoft Office Home & Student 2021* | none | **4.14 GB** | +4.14 GB |
| Microsoft OneNote (en-us)* | none | **4.14 GB** | +4.14 GB |
| Anaconda3 2024.06-1 | none | **4.05 GB** | +4.05 GB |
| ChatCut 0.12.27 | 1.54 GB | **3.08 GB** | +1.54 GB |
| Microsoft Edge | 3.81 GB | **2.94 GB** | −891 MB |
| CapCut | none | **1.83 GB** | +1.83 GB |
| MongoDB Compass | 193 MB | **1.13 GB** | +966 MB |
| Postman | 141 MB | **1.02 GB** | +908 MB |
| Canva | 379 MB | **948 MB** | +569 MB |
| TeraBox | 465 MB | **788 MB** | +323 MB |
| Antigravity | 593 MB | **772 MB** | +179 MB |
| MySQL Server 8.0 | 547 MB | **714 MB** | +166 MB |
| FFmpeg | none | **664 MB** | +664 MB |
| Smart Connect | 134 MB | **522 MB** | +387 MB |
| Zed | 268 MB | **518 MB** | +250 MB |

*\*Office and OneNote share one install folder and are counted once in the total.*

</details>

---

## Desktop Explorer

`cleanwin-explorer.exe` brings everything into one clean, responsive desktop app:

<p align="center">
  <img src="assets/screenshots/02-folder-search.png" alt="Folder-scoped search inside D:\download returning results in 121.0 ms with This folder badge and Search all of D:\ link" width="880" />
  <br />
  <sub><em>Folder-scoped search: searching inside <code>D:\download</code> shows the <strong>This folder</strong> badge, <code>Refresh folder</code>, and one-click <code>Search all of D:\</code>.</em></sub>
</p>

<table>
  <tr>
    <td width="50%" align="center">
      <img src="assets/screenshots/04-grid-view.png" alt="Large icons grid view in CleanWin Explorer with zoom slider" width="100%" />
      <br />
      <sub><em>Large icons view with zoom slider</em></sub>
    </td>
    <td width="50%" align="center">
      <img src="assets/screenshots/03-details-view.jpg" alt="Virtualized details view in CleanWin Explorer" width="100%" />
      <br />
      <sub><em>Virtualized Details view</em></sub>
    </td>
  </tr>
</table>

- **Smooth, non-blocking startup:** Cached background drive monitor (instant USB plug/unplug detection via lightweight bitmask polling, zero background PowerShell churn), shimmer placeholder cards while loading, and no artificial delays.
- **Smart & folder-scoped search:** Automatically indexes personal folders on `C:\` and fixed data drives like `D:\` (skipping USB/network drives and dev noise). Open `D:\Photos` or `C:\Program Files`, and the search bar switches to **`Search Photos`** / **`Search Program Files`** — indexing **only that folder**, with a live check of the open folder and a one-click **Search all of `D:\`** option. Includes a **Cancel** control and crash-safe empty states.
- **Views & real thumbnails:** Extra large / Large / Medium / Small icons, List, Tiles, and Details views with viewport virtualization (smooth even on huge folders), zoom slider (`Ctrl` + scroll), and a collapsible Details preview pane. Image thumbnails skip busy drives so browsing never slows down active copies or locks USB files.
- **Full everyday file operations:** Tabs, breadcrumbs, keyboard shortcuts (`Ctrl+K`, `Ctrl+L`, `Ctrl+C/X/V`, `F2`, `Del`, `Alt+Enter`, `F5`), right-click context menu (`Open`, `Open with...`, `Edit`, `Cut`, `Copy`, `Copy as path`, `Paste`, `Rename`, `Delete` → Recycle Bin, `Show in File Explorer`, `Open in Terminal`, `Properties`), built-in 2 MB text editor, on-demand SHA-256 checksums, and native OS drag-and-drop.
- **Connected devices & network drives:** Browses MTP phones (e.g., Android internal storage) and flags disconnected network drives cleanly.
- **Tidy transfer notifications:** Shows **one** active/latest transfer notification by default with a **`Show more (+N)`** toggle, and auto-dismisses finished transfers after 5 seconds while keeping errors visible until you dismiss them.
- **Built-in storage tools:** **Clean Up**, **Apps**, **Project Bloat** (stale `node_modules` / build folders), **Duplicates** (3-stage SHA-256), **Categories**, and **Tidy** (empty folders & broken shortcuts).

---

## Built-In Safety

CleanWin is strict about keeping your PC and personal data safe:

- **Dry-run by default:** Automated cleanup (`cleanwin clean`) never deletes a byte unless you explicitly approve it.
- **Hardcoded OS & user protection:** Automated bulk cleaning blocks drive roots, `C:\Windows`, `System32`, `WinSxS`, `Program Files` roots, `USERPROFILE`, personal folder subtrees, `.ssh`, and `.gnupg` — even against custom rules.
- **Interactive Explorer freedom:** Deleting, renaming, or editing an individual file you explicitly select inside `Downloads`, `Documents`, `Desktop`, or `Pictures` works naturally, while top-level roots and critical OS directories remain protected (with an Administrator elevation gate for restricted system folders).
- **Recycle Bin & audit logs:** Interactive deletes and optional `--recycle` cleanups go to the Recycle Bin, and every cleanup writes a JSON audit log to `%LOCALAPPDATA%\cleanwin\logs\`.
- **Safe link handling:** Refuses to follow symlink/junction targets during deletion or recursive scans, and verifies matching real packages before removing orphaned npm staging folders.

---

<details>
<summary><b>For builders & contributors (project layout & building from source)</b></summary>
<br />

- **Core engine:** `cmd/cleanwin/`, `cmd/cleanwin-transfer/`, `internal/scanner/` (Win32 + elevated `$MFT`), `internal/index/` (`.cwi`), `internal/rules/`, `internal/cleaner/`, `internal/apps/`, `internal/fileops/`, `internal/analyzer/`, `internal/report/`, `internal/ui/`.
- **Desktop app:** `desktop/` (Wails v2 + React 19 + TypeScript + Vite), with v1 (Fluent 2) preserved in Git history under tag **`v1-retired`**.
- **Build:**
  ```powershell
  # Frontend
  npm --prefix desktop/frontend run build

  # Binaries (Go 1.27+, Windows)
  go build -trimpath -ldflags="-s -w" -o cleanwin.exe ./cmd/cleanwin
  go build -trimpath -ldflags="-s -w -H=windowsgui" -o cleanwin-transfer.exe ./cmd/cleanwin-transfer
  go build -tags "desktop,production" -trimpath -ldflags="-s -w -H=windowsgui" -o cleanwin-explorer.exe ./desktop
  ```
- **Design docs:** [docs/core-engine-design.md](docs/core-engine-design.md) • [docs/desktop-app-design.md](docs/desktop-app-design.md)

</details>

## License

Released under the [MIT License](LICENSE).

<hr />

<div align="center">
  <p><b>If CleanWin saved you time or gigabytes, consider giving it a star.</b></p>
</div>
