# Desktop App Design Doc — CleanWin File Manager (Windows 11 "This PC" Style)

> **Status:** Draft for approval (pre-scaffold)  
> **Goal:** Build a daily-driver Windows 11 "This PC"-style file manager powered directly by our existing Go `cleanwin` engine — keeping `cleanwin.exe` and `cleanwin-transfer.exe` intact as lightweight standalone tools.

---

## 1. Intent, Goals, Non-Goals & Anti-Goals

**Intent:** Replace slow Windows File Explorer / "This PC" for daily browsing, instant drive-scoped searching, fast copying/moving, and one-click storage cleanup — while feeling immediately familiar to Windows 11 users.

**Goals**
- Capture Windows 11 File Explorer's **"This PC"** layout, calmness, and muscle memory (tabs, Back/Forward/Up, breadcrumb bar, command bar, left nav pane, status bar).
- Instant drive-scoped search (`Ctrl+K` or search box on the right of the address bar) backed by our `.cwi` index (`~85ms` over 250k+ files) with zero Windows Search bloat.
- Fast `Copy` / `Move` / `Paste` wired straight to our hybrid `Win32 Parallel` + `Robocopy MT` engine with a compact collapsible transfer drawer.
- Keep `Clean Up`, `Apps`, `Projects`, `Duplicates`, `Categories`, and `Tidy` as quiet sidebar tools using the exact same safety rules and dry-run-first guarantees.
- Ship as a compact single Windows `.exe` (`~8–12 MB`) using Windows 11's built-in Edge WebView2 (no bundled Chromium).

**Non-Goals (v1 UI)**
- Replacing system Open/Save common file dialogs or Explorer shell context menu extensions.
- Cloud storage sync engines (OneDrive/Google Drive APIs) or FTP/SFTP browsing.
- Inline media editing or heavy PDF/video players.

**Anti-Goals**
- Generic SaaS dashboard look (loud gradients, glowing cards, marketing banners, cluttered charts everywhere).
- Freezing the UI thread during scans, hashing, or large file transfers.
- Deleting any file permanently from the UI without explicit confirmation (default delete → Windows Recycle Bin).

---

## 2. Approaches Considered

| Option | Stack | Trade-offs | Decision |
|---|---|---|---|
| **A. Wails v2 + WebView2** | Existing Go engine + React/TypeScript (or Vite) embedded in one `.exe` | Directly imports `internal/*` packages with zero rewrite; uses Windows 11's pre-installed WebView2 (`~8–12 MB` `.exe`, `~40–70 MB` RAM); makes faithful Windows 11 Mica/Fluent styling, tabs, virtualized 100k-row lists, and transfer drawers fast and clean to build. | **Selected** *(my call based on your Windows 11 UI goal)* |
| **B. Pure native Win32 Go** | `user32.dll` / `comctl32.dll` like `cleanwin-transfer.exe` | Ultra-tiny (`~3–4 MB`, `~8 MB` RAM), **but** replicating Windows 11 tabs, Fluent icons, virtual tables, dark/light Mica, and storage views in raw Win32 syscalls is slow and brittle. | Rejected (kept for `cleanwin-transfer.exe` companion) |
| **C. Fyne / Gio** | Native Go GUI toolkit | Single language, **but** adds CGO/C compiler toolchain, larger `.exe` (`20–35 MB`), and non-native look on Windows 11. | Rejected |

---

## 3. Window Layout Wireframe (Windows 11 "This PC" Style)

```text
┌──────────────────────────────────────────────────────────────────────────────┐
│ [🖥️ This PC  ×] [📁 D:\projects  ×] [+]                        ─  □  ×      │  ← Tabbed title bar (Mica)
├──────────────────────────────────────────────────────────────────────────────┤
│  [+] New ▾   │ ✂  📋  📋  ✎  🗑   │   ⇅ Sort ▾   ☰ View ▾   ···              │  ← Command bar
├──────────────────────────────────────────────────────────────────────────────┤
│  ←   →   ↑   ↻  │  🖥️  ›  This PC                           │ 🔍 Search C:\ │  ← Address + instant search
├──────────────────┬───────────────────────────────────────────────────────────┤
│                  │                                                           │
│  ★ Home          │  ▾ Devices and drives (2)                                 │
│  🖥️ This PC  ◄   │                                                           │
│                  │   ┌──────────────────────┐   ┌──────────────────────┐     │
│  ─ Pinned        │   │ [DRV] Local Disk (C:)│   │ [DRV] Data (D:)      │     │
│  ↓ Downloads     │   │ ████████░░░░░        │   │ ████░░░░░░░░░        │     │
│  📄 Documents    │   │ 179 GB free of 357 GB│   │ 28.4 GB free of 53 GB│     │
│  🖼 Pictures     │   │ ⚡ Indexed 2m ago    │   │ ⚡ Indexed 2m ago    │     │
│                  │   └──────────────────────┘   └──────────────────────┘     │
│  ─ Drives        │                                                           │
│  ▸ Local Disk C: │  ▾ Quick Storage Health                                   │
│  ▸ Data D:       │   Safe to clean: 4.26 GB  ·  Caches: 18.7 GB  ·  Open →   │
│                  │                                                           │
│  ─ Tools         │  (When inside a folder: virtualized Windows 11 details    │
│  🧹 Clean Up     │   table — Name | Date modified | Type | Size — with       │
│  📦 Apps         │   double-click open, Cut/Copy/Paste, Delete→Recycle Bin)  │
│  🛠 Projects     │                                                           │
│  ⧉ Duplicates   │                                                           │
│  ◫ Categories   │                                                           │
│                  │                                                           │
├──────────────────┴───────────────────────────────────────────────────────────┤
│  Transfers ▾  Copying quest haven → C:\testing  [██████████░░] 1.2 GB/s  ✕  │  ← Collapsible drawer
├──────────────────────────────────────────────────────────────────────────────┤
│  2 drives  ·  Index: C:\ ready (940k files)  ·  Non-elevated       ☰  ⊞    │  ← Status bar
└──────────────────────────────────────────────────────────────────────────────┘
```

### Visual System (Windows 11 Fluent Tokens)
- **Theme:** Follows Windows 11 system Light / Dark mode automatically (plus manual toggle in Settings).
- **Typography:** `Segoe UI Variable` (fallback `Segoe UI`, system UI); tabular numerals (`font-variant-numeric: tabular-nums`) on sizes, dates, and transfer speeds.
- **Surfaces (Dark):** Mica outer frame `#202020`, elevated pane `#2c2c2c` / `#272727`, subtle `1px solid rgba(255,255,255,0.06)` dividers, rounded `8px` cards/tabs/menus, Windows 11 blue accent `#60cdff` (dark) / `#0067c0` (light).
- **Surfaces (Light):** Mica outer frame `#f3f3f3`, pane `#ffffff` / `#f9f9f9`, subtle `1px solid rgba(0,0,0,0.06)` dividers.
- **Icons:** Clean uniform vector Fluent-style icons (folders, drives, file types by extension, toolbar actions) — zero emojis in the actual app UI.
- **Motion:** Quiet 120–160ms Windows 11 opacity/slide transitions only on tab switches, drawers, and dropdowns.

---

## 4. Go Backend ↔ Wails v2 Bridge

The new app lives under `desktop/` (reusing `cleanwin/internal/*` directly via Go module import — **zero duplicated engine logic**):

| Go Binding Method | Wraps Package | Purpose |
|---|---|---|
| `ListDrives()` | `os` + `windows.GetDiskFreeSpaceEx` + `internal/index` | Returns `C:`, `D:`, labels, free/total bytes, filesystem (`NTFS`), index age/count |
| `ListDir(path)` | `internal/scanner` (`FindFirstFileExW`) | Instant folder listing (name, size, modtime, dir/file, ext, hidden/reparse flags) |
| `OpenPath(path)` / `RevealInExplorer(path)` | `shell32` `ShellExecuteW` | Double-click opens files with default Windows app; fallback context option |
| `SearchDrive(query, root, opts)` | `internal/index` + `internal/fileops.Search` | Instant drive-scoped search; auto-builds index in background if missing |
| `BuildIndex(root)` / `GetIndexStatus()` | `internal/index` + `internal/scanner` | Builds/refreshes `.cwi` snapshot (uses `$MFT` automatically if elevated) |
| `StartTransfer(src, dst, opts)` / `CancelTransfer(id)` | `internal/fileops.Transfer` | Streams live progress events (`transfer:progress`, `transfer:done`) via Wails events |
| `DeleteItems(paths, permanent)` | `internal/cleaner` (`SHFileOperationW`) | Sends to **Recycle Bin** by default; enforces `isProtectedPath` denylist |
| `RenameItem(src, newName)` / `CreateFolder(parent, name)` | `os.Rename` / `os.Mkdir` | Standard explorer actions with clean validation |
| `ScanQuickBloat()` / `ApplyClean(tier, ruleIDs, recycle)` | `internal/rules` + `internal/cleaner` | Powers **Clean Up** view (always preview-first before applying) |
| `GetApps(includeMSIX)` | `internal/apps` | Powers **Apps** view (Reported vs Actual table) |
| `GetCategories(root)` / `GetProjects(root)` / `GetDupes(root, minMB)` / `GetTidy(root)` | `internal/fileops` | Powers the remaining sidebar tools off the cached index |

### Live Index Freshness Plan
- **v1 (ships immediately):** Load saved `.cwi` on launch (`~150–250ms` for 940k files). If missing, show results via quick live scan while indexing in the background. Add a 1-click refresh icon on each drive tile + auto-update local cache on our own `CreateFolder` / `Rename` / `Delete` / `Transfer` actions!
- **v2 (next slice):** NTFS **USN Journal delta sync** (elevated) + lightweight directory watch for instant background updates whenever external apps write files.

---

## 5. Folder Layout

```text
D:\Actually solving a problem\
├── cmd/cleanwin/               # Existing CLI (unchanged)
├── cmd/cleanwin-transfer/      # Existing 2.5 MB Win32 transfer GUI (unchanged)
├── internal/                   # Shared Go core engine (reused directly by desktop/)
├── desktop/                    # Wails v2 app ("CleanWin Explorer")
│   ├── main.go                 # Wails bootstrap (Mica/frameless option, window state)
│   ├── app.go                  # Go methods bound to frontend
│   ├── wails.json
│   └── frontend/               # Minimal React + TypeScript + Vite (virtualized list, Fluent tokens)
└── docs/
```

---

## 6. Build Milestones (Vertical Slices)

1. **Shell & "This PC" View:** Wails v2 window with Windows 11 Mica styling, Light/Dark system theme, tabs, left nav pane, `This PC` drive cards with real usage bars & index status.
2. **Fast Folder Browser + Instant Drive Search:** Virtualized details table (`Name | Date modified | Type | Size`), breadcrumb bar, Back/Forward/Up, double-click open, keyboard shortcuts (`Ctrl+K`, `Ctrl+T`, `Ctrl+W`, `F2`, `Delete`), and instant search scoped to the current drive.
3. **File Ops + Transfer Drawer:** Command bar (`New Folder`, `Cut`, `Copy`, `Paste`, `Rename`, `Delete` → Recycle Bin), drag & drop, and bottom collapsible transfer drawer (`Win32 Parallel` + `Robocopy MT`).
4. **Sidebar Utility Views:** `Clean Up` (Tier 0/1/2 preview + safe apply), `Apps` (Reported vs Actual), `Projects`, `Duplicates`, `Categories`, and `Tidy`.
5. **Polish & Release Build:** Windows 11 app icon, keyboard navigation polish, USN Journal incremental index sync, single `.exe` build verified on your PC.

---

## 7. Open Calls Before Scaffolding

1. **Frontend setup:** Wails v2 + React/TypeScript (tiny, clean, great for virtualized 100k-row lists) — confirm you're okay with installing **Node.js (LTS)** if missing + **Wails CLI** (`go install github.com/wailsapp/wails/v2/cmd/wails@latest`)? *(End users running the `.exe` do NOT need Node or Go.)*
2. **Default view & theme:** Follow Windows 11 system Light/Dark theme automatically, opening to **This PC** with a single tab (new tabs via `+` / `Ctrl+T`)?
3. **File opening behavior:** Standard Windows **double-click** to open files/folders, single-click to select?
