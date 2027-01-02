<div align="center">

<img src="assets/cleanwin-icon.png" alt="CleanWin logo" width="96" height="96" />

<h1>cleanwin</h1>

<p><strong>See where your disk space really went, clean it safely, and move files fast.</strong></p>

<p><em>An open-source Windows disk analyzer, safe cleaner, app storage auditor, file indexer<br />and multi-threaded transfer engine, written in Go.</em></p>

<p>
  <img src="https://img.shields.io/badge/Go-00ADD8?style=for-the-badge&logo=go&logoColor=white" alt="Written in Go" />
  <img src="https://img.shields.io/badge/Platform-Windows-6366f1?style=for-the-badge&labelColor=1e1e2e" alt="Platform: Windows" />
  <img src="https://img.shields.io/badge/CGO-Disabled-6366f1?style=for-the-badge&labelColor=1e1e2e" alt="CGO disabled" />
  <img src="https://img.shields.io/badge/License-MIT-6366f1?style=for-the-badge&labelColor=1e1e2e" alt="License: MIT" />
</p>

<p>
  <a href="#features"><b>Features</b></a> •
  <a href="#quick-start"><b>Quick Start</b></a> •
  <a href="#benchmarks"><b>Benchmarks</b></a> •
  <a href="#disk-cleanup"><b>Disk Cleanup</b></a> •
  <a href="#app-storage"><b>App Storage</b></a> •
  <a href="#safety-model"><b>Safety</b></a> •
  <a href="#architecture"><b>Architecture</b></a>
</p>

</div>

<hr />

> [!IMPORTANT]
> **Dry-run is always the default.** `cleanwin clean` never deletes anything unless you pass `--apply`.

## Overview

`cleanwin` ships as small, single-file `.exe` binaries built with `CGO_ENABLED=0`. Its only external dependency is `golang.org/x/sys/windows`.

<div align="center">

| Binary | Size | Purpose |
|:---|---:|:---|
| `cleanwin.exe` | **3.94 MB** | Full core engine and CLI |
| `cleanwin-transfer.exe` | **2.49 MB** | Standalone native Win32 file transfer GUI: drag and drop, no console window, no Electron or WebView2 |

</div>

## Features

<table>
  <tr>
    <td width="50%" valign="top">
      <h3>Analyze</h3>
      <ul>
        <li>Parallel drive scanning, plus a raw NTFS <code>$MFT</code> parser when elevated</li>
        <li>Largest files, top directories and extension rollups</li>
        <li>File categories and 3-stage duplicate detection</li>
        <li>Real storage use per installed app</li>
      </ul>
    </td>
    <td width="50%" valign="top">
      <h3>Clean</h3>
      <ul>
        <li>Rule-based cleanup with explicit safety tiers</li>
        <li>Stale project bloat finder</li>
        <li>Empty folder and shortcut tidying</li>
        <li>Recycle Bin support and JSON audit logs</li>
      </ul>
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <h3>Search</h3>
      <ul>
        <li>Compact binary <code>.cwi</code> index</li>
        <li>In-memory search across the cached index</li>
        <li>JSON output for scripting and UI integration</li>
      </ul>
    </td>
    <td width="50%" valign="top">
      <h3>Transfer</h3>
      <ul>
        <li>Multi-threaded <code>CopyFileExW</code> engine</li>
        <li>Live progress, auto-rename and SHA-256 verification</li>
        <li>Optional <code>robocopy /MT</code> backend for bulk jobs</li>
        <li>Native Win32 GUI</li>
      </ul>
    </td>
  </tr>
</table>

## Quick Start

**Build from source**

```powershell
$env:CGO_ENABLED = "0"
go build ./cmd/cleanwin
go build -ldflags "-H=windowsgui" ./cmd/cleanwin-transfer
```

**Common commands**

```powershell
cleanwin scan --quick              # check built-in bloat rules
cleanwin scan C:\                  # full drive scan
cleanwin apps                      # real size of installed apps
cleanwin index build D:\           # build a search index
cleanwin search "ollama" D:\       # search the index
cleanwin projects D:\              # find project bloat
cleanwin clean                     # preview cleanup (dry run)
cleanwin clean --apply             # perform cleanup
```

**All commands:** `scan` `index` `apps` `projects` `tidy` `search` `categories` `dupes` `cp` `mv` `clean` `rules` `gui`

## Benchmarks

All figures were measured on one Windows laptop, where `C:` and `D:` are partitions on the same NVMe drive.

### File transfer

| Workload | Baseline | cleanwin | Result |
|:---|---:|---:|:---|
| `node_modules` project (~50 MB, many small files) | Explorer: over 3 min | **2.41 s** cold, **1.99 s** repeat (16 workers) | **~75–90× faster** |
| Large ISO and archive folder (56 files, 4.55 GB) | v1: 7.11 s (655 MB/s) | **3.78 s** (1.20 GB/s) | **1.88× faster** |
| Mixed downloads (9,677 files, 3.62 GB) | v1: 22.47 s (185 MB/s) | **10.17 s** (365 MB/s) | **2.2× faster** than v1 |

> [!NOTE]
> On the mixed downloads workload, `robocopy /MT:16` is still quicker (8.99 s cold, 7.56 s warm). Use `--engine robocopy`, or the **Robocopy MT** dropdown in the GUI, for peak bulk throughput when you don't need live mid-file progress, auto-rename or `--verify`.
>
> Raising to 32 workers on the same downloads folder slowed the copy to 18.93 s (196 MB/s), so 8–16 workers is the sweet spot on a single NVMe drive.

<details>
<summary><b>Large-file Win32 API micro-benchmarks</b></summary>
<br />

**2.01 GB file (`D:\` to `C:\`)**

| Strategy | Time | Throughput |
|:---|---:|---:|
| `CopyFileExW`, buffered, cold | **1.69 s** | **1,193.7 MB/s** |
| `io.CopyBuffer`, 4 MB, warm | 2.56 s | 786.4 MB/s |
| `CopyFileExW`, buffered, warm | **1.08 s** | **1,871.2 MB/s** |
| `CopyFileExW`, `NO_BUFFERING`, warm | 1.89 s | 1,063.9 MB/s |

**2.14 GB file (`D:\` to `C:\`, initial API sweep)**

| Strategy | Time | Throughput |
|:---|---:|---:|
| `io.CopyBuffer`, 4 MB, cold | 5.10 s | 420.1 MB/s |
| Double-buffer async, 3 × 8 MB, warm | 1.52 s | 1,407.1 MB/s |
| `CopyFileExW`, buffered, warm | **1.33 s** | **1,615.4 MB/s** |
| `CopyFile2`, buffered, warm | 1.80 s | 1,190.8 MB/s |
| `CopyFileExW`, `NO_BUFFERING`, warm | 2.31 s | 926.4 MB/s |
| `CopyFile2`, `NO_BUFFERING`, warm | 2.30 s | 932.0 MB/s |

</details>

### Scanning, indexing and search

| Operation | Dataset | Time |
|:---|:---|---:|
| `scan --quick`, single-threaded (before) | Built-in bloat rules | 6.28 s |
| `scan --quick`, parallel (after, with 2 extra Tier 2 rules) | Built-in bloat rules | **2.18 s** |
| `scan C:\`, non-elevated, cold | 940,023 files, 185,387 dirs (157 GB) | **23.08 s** |
| `apps`, full scan and registry correlation, warm | 81 installed apps | **8.72 s** |
| `index build D:\` | 257,377 files, 22,828 dirs | **2.8 s** |
| `search "ollama" D:\`, cached index | 257,377 files | **85.5 ms** |
| `projects D:\`, cached index | 257,377 files | **Instant** |

The full `C:\` scan skipped 250 protected directories cleanly. The `projects` run found 2.94 GB of project bloat, 2.77 GB of it untouched for 14 days or more (up to 249 days).

## Disk Cleanup

Windows Settings focuses on basic OS temp files and misses most developer caches, orphaned staging folders and large AI or browser payloads. On the same `C:\` drive, `cleanwin` sorted about **35.0 GB** into safety tiers. A further 10.63 GB Claude Desktop VM bundle had already been removed before this scan.

<div align="center">

| Tier | Meaning | Found |
|:---|:---|---:|
| **0: Safe** | Disposable leftovers | **4.26 GB** |
| **1: Cache** | Can be downloaded again | **18.7 GB** |
| **2: Review** | Never bulk-cleaned | **12.0 GB** |

</div>

<details>
<summary><b>Tier 0: Safe to delete</b></summary>
<br />

| Rule ID | Location | Size | Windows Settings |
|:---|:---|---:|:---|
| `vscode-cached-vsix` | `%APPDATA%\Code\CachedExtensionVSIXs` | **2.16 GB** | Missed |
| `user-temp` | `%LOCALAPPDATA%\Temp` (skips 184 KB recent or locked) | **956 MB** | Partial |
| `npm-orphaned-temp` | `%APPDATA%\npm\node_modules\@opencode\.cli-A5pbNA7D` | **531 MB** | Missed |
| `npm-orphaned-temp` | `%APPDATA%\npm\node_modules\@anthropic-ai\.claude-code-RGUjEX2p` | **313 MB** | Missed |
| `windows-crash-dumps` | `%LOCALAPPDATA%\CrashDumps` | **334 MB** | Inconsistent |
| `vscode-cached-data` | `%APPDATA%\Code\CachedData` | **24.8 MB** | Missed |

</details>

<details>
<summary><b>Tier 1: Re-downloadable cache</b></summary>
<br />

| Rule ID | Location | Size | Windows Settings |
|:---|:---|---:|:---|
| `npm-cache` | `%LOCALAPPDATA%\npm-cache` | **16.7 GB** | Missed |
| `playwright-browsers` | `%LOCALAPPDATA%\ms-playwright` | **977 MB** | Missed |
| `puppeteer-cache` | `%USERPROFILE%\.cache\puppeteer` | **680 MB** | Missed |
| `pnpm-cache` | `%LOCALAPPDATA%\pnpm-cache` | **296 MB** | Missed |
| `go-build-cache` | `%LOCALAPPDATA%\go-build` | **135 MB** | Missed |

</details>

<details>
<summary><b>Tier 2: Review required</b></summary>
<br />

| Rule ID | Location | Size | Windows Settings |
|:---|:---|---:|:---|
| `ollama-models` | `%USERPROFILE%\.ollama\models\blobs` | **8.00 GB** | Missed |
| `chrome-optguide-model` | `%LOCALAPPDATA%\Google\Chrome\User Data\OptGuideOnDeviceModel` | **3.98 GB** | Missed |

</details>

<details>
<summary><b>Other large items found (not auto-cleaned)</b></summary>
<br />

| Item | Size |
|:---|---:|
| Android emulator system image (`system.img`) | 2.62 GB |
| MongoDB debug symbols (`mongod.pdb`, `mongos.pdb`) | ~1.90 GB |
| Windows Installer MSIs (hard-protected, needed for repair and uninstall) | 1.44 GB |

</details>

## App Storage

Windows Settings relies on the registry's `EstimatedSize` value, which is often stale, missing or blind to `AppData`. `cleanwin` correlates the registry with the scanned file tree.

<div align="center">

| Apps audited | Windows reported | cleanwin detected | Gap |
|:---:|:---:|:---:|:---:|
| **81** (15 with no size) | **19.6 GB** | **83.5 GB** | **4.3×** |

</div>

| Application | Windows | cleanwin | Difference |
|:---|---:|---:|---:|
| Node.js | 103 MB | **22.0 GB** | +21.9 GB |
| Visual Studio Code (User) | 1,009 MB | **13.1 GB** | +12.1 GB |
| Ollama 0.30.6 | 3.00 GB | **11.6 GB** | +8.64 GB |
| Google Chrome | 496 MB | **5.98 GB** | +5.50 GB |
| Brave | 564 MB | **4.31 GB** | +3.76 GB |

<details>
<summary><b>Show more applications</b></summary>
<br />

| Application | Windows | cleanwin | Difference |
|:---|---:|---:|---:|
| Microsoft Office Home and Student 2021* | none | **4.14 GB** | +4.14 GB |
| Microsoft OneNote (en-us)* | none | **4.14 GB** | +4.14 GB |
| Anaconda3 2024.06-1 | none | **4.05 GB** | +4.05 GB |
| ChatCut 0.12.27 | 1.54 GB | **3.08 GB** | +1.54 GB |
| Microsoft Edge | 3.81 GB | **2.94 GB** | -891 MB |
| CapCut | none | **1.83 GB** | +1.83 GB |
| MongoDB Compass | 193 MB | **1.13 GB** | +966 MB |
| Postman 11.99.0 | 141 MB | **1.02 GB** | +908 MB |
| Canva | 379 MB | **948 MB** | +569 MB |
| TeraBox | 465 MB | **788 MB** | +323 MB |
| Antigravity 2.36.0 | 593 MB | **772 MB** | +179 MB |
| MySQL Server 8.0 | 547 MB | **714 MB** | +166 MB |
| FFmpeg | none | **664 MB** | +664 MB |
| Smart Connect | 134 MB | **522 MB** | +387 MB |
| Zed | 268 MB | **518 MB** | +250 MB |

*Office and OneNote share one install folder, so it is counted only once in the total.

</details>

## Safety Model

| Protection | What it does |
|:---|:---|
| **Dry-run by default** | Nothing is deleted without `--apply` |
| **Hardcoded denylist** | Blocks drive roots, Windows system folders, Program Files roots, user profile and personal folders, `.ssh` and `.gnupg`, even against custom `--rules` |
| **Link containment** | Refuses symlink and junction targets and verifies parent paths |
| **Safety tiers** | `safe`, `cache`, `review` (needs `--rule <id>`, with process guards) and `protected` |
| **Sibling verification** | Confirms the real package exists before matching npm staging folders |
| **Recovery and audit** | Skips locked or recent files, supports `--recycle`, logs to `%LOCALAPPDATA%\cleanwin\logs\` |

## Architecture

| Path | Responsibility |
|:---|:---|
| `cmd/cleanwin/` | CLI entry point |
| `cmd/cleanwin-transfer/` | Transfer GUI launcher |
| `internal/scanner/` | Parallel Win32 and `$MFT` scanners, flat parent-indexed tree |
| `internal/index/` | `.cwi` snapshot format |
| `internal/rules/` | Embedded rule catalog, overrides and guards |
| `internal/cleaner/` | Dry-run planner, denylist, Recycle Bin, audit log |
| `internal/apps/` | Registry and MSIX app correlation |
| `internal/fileops/` | Search, categories, duplicates, projects, tidy and transfer |
| `internal/analyzer/` | Directory, file and extension rollups |
| `internal/report/` | Table and JSON output |
| `internal/ui/` | Native Win32 transfer window |

See the [core engine design document](docs/core-engine-design.md) for the original design.

## License

Released under the MIT License.

<hr />

<div align="center">
  <p><b>If cleanwin freed up some space for you, consider giving it a star.</b></p>
</div>
