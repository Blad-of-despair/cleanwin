import React, { useCallback, useEffect, useRef, useState } from 'react';
import { api, onEvent, onFileDrop } from './api';
import {
  baseNameOf,
  driveRootOf,
  formatBytes,
  formatETA,
  formatRelativeTime,
  parentDirOf,
  splitBreadcrumbs,
} from './format';
import {
  BackIcon,
  ChevronRightIcon,
  CleanWinLogo,
  CloseIcon,
  ComputerIcon,
  CopyIcon,
  CutIcon,
  DriveIcon,
  DriveMiniIcon,
  FolderIcon,
  ForwardIcon,
  MaxIcon,
  MinIcon,
  NavIcon,
  NetworkDriveIcon,
  PasteIcon,
  PhoneIcon,
  PlusIcon,
  RefreshIcon,
  RenameIcon,
  SearchIcon,
  SunMoonIcon,
  TrashIcon,
  UpIcon,
} from './icons';
import { FolderTable, SearchTable, SortKey } from './components/VirtualList';
import { FileGridView, useItemThumbnail } from './components/FileGridView';
import { ContextMenu, ContextMenuItem } from './components/ContextMenu';
import { EditorModal, isEditableFile, PropertiesModal } from './components/OverlayModals';
import {
  AppsView,
  CategoriesView,
  CleanUpView,
  DupesView,
  ProjectsView,
  TidyView,
} from './components/ToolsViews';
import type {
  AppInfo,
  DirItem,
  DriveInfo,
  QuickBloatSummary,
  SearchHit,
  ShellDevice,
  TabState,
  TransferEvent,
  ViewKind,
  ViewMode,
} from './types';

function makeTab(view: ViewKind = 'thispc', path = ''): TabState {
  const id = `tab-${Math.random().toString(36).slice(2, 9)}`;
  return {
    id,
    view,
    path,
    searchQuery: '',
    searchRoot: path ? driveRootOf(path) : 'C:\\',
    history: [{ view, path }],
    historyIdx: 0,
  };
}

function tabTitle(t: TabState, drives: DriveInfo[], shellDevices: ShellDevice[]): string {
  switch (t.view) {
    case 'thispc':
      return 'This PC';
    case 'search':
      return `Search: ${t.searchQuery || t.searchRoot}`;
    case 'cleanup':
      return 'Clean Up';
    case 'apps':
      return 'Installed Apps';
    case 'projects':
      return 'Project Bloat';
    case 'dupes':
      return 'Duplicates';
    case 'categories':
      return 'Categories';
    case 'tidy':
      return 'Tidy';
    case 'shellfolder': {
      const dev = shellDevices.find((d) => d.path === t.path);
      if (dev) return dev.name;
      return baseNameOf(t.path) || 'Device';
    }
    case 'folder': {
      const rootMatch = drives.find((d) => d.root.toLowerCase() === t.path.toLowerCase());
      if (rootMatch) return `${rootMatch.label} (${rootMatch.letter}:)`;
      return baseNameOf(t.path) || 'Folder';
    }
  }
}

const VIEW_MODES: { id: ViewMode; label: string; zoom: number }[] = [
  { id: 'xl', label: 'Extra large icons', zoom: 120 },
  { id: 'lg', label: 'Large icons', zoom: 88 },
  { id: 'md', label: 'Medium icons', zoom: 64 },
  { id: 'sm', label: 'Small icons', zoom: 44 },
  { id: 'list', label: 'List', zoom: 44 },
  { id: 'details', label: 'Details', zoom: 44 },
  { id: 'tiles', label: 'Tiles', zoom: 56 },
];

const DetailsPane: React.FC<{
  item: DirItem | null;
  readOnly?: boolean;
  onOpen: (item: DirItem) => void;
}> = ({ item, readOnly, onOpen }) => {
  const thumb = useItemThumbnail(item, Boolean(item && !readOnly), 320);
  if (!item) {
    return (
      <aside className="details-pane">
        <div style={{ fontSize: 14, fontWeight: 500 }}>Details</div>
        <div className="details-preview">No item selected</div>
        <div style={{ fontSize: 12.5, color: 'var(--text-secondary)', lineHeight: 1.5 }}>
          Select a file or folder to preview its thumbnail and metadata. Double-click to open.
        </div>
      </aside>
    );
  }
  return (
    <aside className="details-pane">
      <div style={{ fontSize: 14, fontWeight: 500 }}>Details</div>
      <div className="details-preview">
        {thumb ? (
          <img src={thumb} alt={item.name} />
        ) : item.is_dir ? (
          <FolderIcon size={48} />
        ) : (
          <span style={{ fontSize: 13, fontWeight: 500 }}>{item.ext ? item.ext.toUpperCase() : 'FILE'}</span>
        )}
      </div>
      <div style={{ fontSize: 14, fontWeight: 500, wordBreak: 'break-word' }}>{item.name}</div>
      <div className="details-meta-row">
        <span>Type</span>
        <span>{item.is_dir ? 'Folder' : item.ext ? `${item.ext.replace(/^\./, '').toUpperCase()} file` : 'File'}</span>
      </div>
      <div className="details-meta-row">
        <span>Size</span>
        <span>{item.is_dir ? '—' : item.cloud ? 'Cloud' : formatBytes(item.size_bytes)}</span>
      </div>
      <button className="cmd-btn primary" style={{ justifyContent: 'center', marginTop: 4 }} onClick={() => onOpen(item)}>
        Open
      </button>
    </aside>
  );
};

export const App: React.FC = () => {
  const [info, setInfo] = useState<AppInfo | null>(null);
  const [theme, setTheme] = useState<'dark' | 'light'>('dark');
  const [drives, setDrives] = useState<DriveInfo[]>([]);
  const [drivesLoaded, setDrivesLoaded] = useState(false);
  const [shellDevices, setShellDevices] = useState<ShellDevice[]>([]);
  const [bloat, setBloat] = useState<QuickBloatSummary | null>(null);

  const [tabs, setTabs] = useState<TabState[]>(() => [makeTab('thispc')]);
  const [activeTabId, setActiveTabId] = useState<string>(() => tabs[0]?.id ?? '');
  const activeTab = tabs.find((t) => t.id === activeTabId) ?? tabs[0];

  const [dirItems, setDirItems] = useState<DirItem[]>([]);
  const [dirError, setDirError] = useState('');
  const [dirLoading, setDirLoading] = useState(false);
  const [searchHits, setSearchHits] = useState<SearchHit[]>([]);
  const [searchLoading, setSearchLoading] = useState(false);
  const [searchMeta, setSearchMeta] = useState<{
    total: number;
    ms: number;
    error: string;
    scope: string;
    scopeDir: string;
    hasFull: boolean;
    isOS: boolean;
    autoRefreshing: boolean;
  }>({
    total: 0,
    ms: 0,
    error: '',
    scope: 'none',
    scopeDir: '',
    hasFull: false,
    isOS: false,
    autoRefreshing: false,
  });
  const [searchDraft, setSearchDraft] = useState('');

  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [sortKey, setSortKey] = useState<SortKey>('name');
  const [sortAsc, setSortAsc] = useState(true);
  const [viewMode, setViewMode] = useState<ViewMode>('lg');
  const [zoomPx, setZoomPx] = useState<number>(88);
  const [showDetails, setShowDetails] = useState<boolean>(false);
  const [viewMenuOpen, setViewMenuOpen] = useState<boolean>(false);
  const [snackbar, setSnackbar] = useState<string>('');
  const snackTimerRef = useRef<number | null>(null);

  const showSnack = useCallback((msg: string) => {
    setSnackbar(msg);
    if (snackTimerRef.current) window.clearTimeout(snackTimerRef.current);
    snackTimerRef.current = window.setTimeout(() => setSnackbar(''), 3200);
  }, []);

  const applyViewMode = (mode: ViewMode) => {
    const found = VIEW_MODES.find((v) => v.id === mode);
    setViewMode(mode);
    if (found) setZoomPx(found.zoom);
    setViewMenuOpen(false);
  };

  const applyZoom = (nextPx: number) => {
    const c = Math.max(40, Math.min(136, nextPx));
    setZoomPx(c);
    if (c >= 108) setViewMode('xl');
    else if (c >= 76) setViewMode('lg');
    else if (c >= 56) setViewMode('md');
    else setViewMode('sm');
  };

  const [editingAddr, setEditingAddr] = useState(false);
  const [addrDraft, setAddrDraft] = useState('');

  const [clipboard, setClipboard] = useState<{ paths: string[]; cut: boolean } | null>(null);
  const [txEngine, setTxEngine] = useState<'win32' | 'robocopy'>('win32');
  const [transfers, setTransfers] = useState<TransferEvent[]>([]);
  const [showAllTransfers, setShowAllTransfers] = useState(false);
  const [indexingMsg, setIndexingMsg] = useState('');
  const [dropNavKey, setDropNavKey] = useState('');

  const [ctxMenu, setCtxMenu] = useState<{ x: number; y: number; items: ContextMenuItem[] } | null>(null);
  const [editorPath, setEditorPath] = useState<string | null>(null);
  const [propsPath, setPropsPath] = useState<string | null>(null);
  const [modal, setModal] = useState<
    | null
    | { kind: 'newfolder' }
    | { kind: 'rename'; path: string; current: string }
    | { kind: 'delete'; paths: string[] }
  >(null);
  const [modalInput, setModalInput] = useState('');

  const searchInputRef = useRef<HTMLInputElement>(null);
  const executeSearchRef = useRef<((q: string, root: string, liveDir: string, fromAuto?: boolean) => Promise<void>) | null>(null);
  const txTimersRef = useRef<Map<string, number>>(new Map());
  const folderRefreshTimerRef = useRef<number | null>(null);
  const activeTabRef = useRef(activeTab);
  activeTabRef.current = activeTab;

  const dismissTransfer = useCallback((id: string) => {
    const t = txTimersRef.current.get(id);
    if (t !== undefined) {
      window.clearTimeout(t);
      txTimersRef.current.delete(id);
    }
    setTransfers((prev) => prev.filter((p) => p.id !== id));
  }, []);

  const scheduleAutoDismiss = useCallback((id: string, delayMs: number) => {
    const existing = txTimersRef.current.get(id);
    if (existing !== undefined) window.clearTimeout(existing);
    const tid = window.setTimeout(() => {
      txTimersRef.current.delete(id);
      setTransfers((prev) => prev.filter((p) => p.id !== id));
    }, delayMs);
    txTimersRef.current.set(id, tid);
  }, []);

  const refreshDrives = useCallback(async (includeDevices = true) => {
    try {
      await api.refreshDrives(includeDevices);
    } catch {
      /* ignore */
    }
  }, []);

  useEffect(() => {
    void (async () => {
      try {
        const appInfo = await api.getAppInfo();
        setInfo(appInfo);
        setTheme(appInfo.prefer_dark ? 'dark' : 'light');
      } catch {
        /* ignore */
      }
      // Load cached drive snapshot immediately; background monitor emits devices & bloat asynchronously.
      try {
        const initialDrives = await api.listDrives();
        if (initialDrives) setDrives(initialDrives);
      } catch {
        /* ignore */
      } finally {
        setDrivesLoaded(true);
      }
      try {
        const cachedBloat = await api.getCachedQuickBloat();
        if (cachedBloat) setBloat(cachedBloat);
      } catch {
        /* ignore */
      }
    })();
    return () => {
      txTimersRef.current.forEach((tid) => window.clearTimeout(tid));
      txTimersRef.current.clear();
      if (folderRefreshTimerRef.current !== null) {
        window.clearTimeout(folderRefreshTimerRef.current);
      }
    };
  }, []);

  useEffect(() => {
    document.documentElement.setAttribute('data-theme', theme);
  }, [theme]);

  const loadFolder = useCallback(async (path: string) => {
    setDirError('');
    setDirLoading(true);
    try {
      const items = await api.listDir(path);
      setDirItems(Array.isArray(items) ? items : []);
    } catch (e) {
      setDirItems([]);
      setDirError(String(e));
    } finally {
      setDirLoading(false);
    }
  }, []);

  const loadShellFolder = useCallback(async (shellPath: string) => {
    setDirError('');
    setDirLoading(true);
    try {
      const items = await api.listShellFolder(shellPath);
      setDirItems(Array.isArray(items) ? items : []);
    } catch (e) {
      setDirItems([]);
      setDirError(String(e));
    } finally {
      setDirLoading(false);
    }
  }, []);

  // Subscribe once to background monitor & job events (never re-subscribe on folder navigation).
  useEffect(() => {
    const offs = [
      onEvent<DriveInfo[]>('drives:updated', (list) => {
        setDrives(Array.isArray(list) ? list : []);
        setDrivesLoaded(true);
      }),
      onEvent<ShellDevice[]>('devices:updated', (list) => {
        setShellDevices(Array.isArray(list) ? list : []);
      }),
      onEvent<QuickBloatSummary>('bloat:updated', (summary) => {
        if (summary) setBloat(summary);
      }),
      onEvent<TransferEvent>('transfer:progress', (ev) => {
        setTransfers((prev) => {
          const idx = prev.findIndex((p) => p.id === ev.id);
          if (idx === -1) return [ev, ...prev].slice(0, 12);
          const next = [...prev];
          next[idx] = ev;
          return next;
        });
      }),
      onEvent<TransferEvent>('transfer:done', (ev) => {
        setTransfers((prev) => {
          const idx = prev.findIndex((p) => p.id === ev.id);
          if (idx === -1) return [ev, ...prev].slice(0, 12);
          const next = [...prev];
          next[idx] = ev;
          return next;
        });
        // Auto-dismiss finished transfers (keep errors visible until manually dismissed).
        if (!ev.error) {
          scheduleAutoDismiss(ev.id, ev.cancelled ? 4000 : 5000);
        }
        // Debounce folder reload when multiple transfers complete back-to-back.
        const cur = activeTabRef.current;
        if (cur.view === 'folder') {
          if (folderRefreshTimerRef.current !== null) {
            window.clearTimeout(folderRefreshTimerRef.current);
          }
          const targetPath = cur.path;
          folderRefreshTimerRef.current = window.setTimeout(() => {
            folderRefreshTimerRef.current = null;
            if (activeTabRef.current.view === 'folder' && activeTabRef.current.path === targetPath) {
              void loadFolder(targetPath);
            }
          }, 350);
        }
      }),
      onEvent<{ root: string; files: number; scope?: string }>('index:progress', (ev) => {
        const kind =
          ev.scope === 'folder'
            ? 'folder'
            : ev.scope === 'personal'
            ? 'personal folders'
            : ev.scope === 'smart'
            ? 'smart index'
            : 'full index';
        setIndexingMsg(`Indexing ${ev.root} (${kind}: ${ev.files.toLocaleString()} items)...`);
      }),
      onEvent<{ root: string; scope?: string; cancelled?: boolean; error?: string }>('index:done', (ev) => {
        if (ev.error) {
          setIndexingMsg(`Index failed: ${ev.error}`);
        } else {
          setIndexingMsg('');
        }
        setSearchMeta((prev) => (prev.autoRefreshing ? { ...prev, autoRefreshing: false } : prev));
        void refreshDrives(false);
        // Calm auto-re-run: ONLY re-run if still on the exact search tab for this drive or folder.
        const cur = activeTabRef.current;
        const evLower = (ev.root || '').toLowerCase().replace(/\\+$/, '');
        const scopeLower = (cur.searchScopeDir || '').toLowerCase().replace(/\\+$/, '');
        const rootLower = (cur.searchRoot || '').toLowerCase().replace(/\\+$/, '');
        const matchesTab =
          ev.scope === 'folder'
            ? Boolean(scopeLower) && evLower === scopeLower
            : evLower === rootLower;
        if (
          !ev.cancelled &&
          !ev.error &&
          cur.view === 'search' &&
          cur.searchQuery &&
          matchesTab
        ) {
          void executeSearchRef.current?.(cur.searchQuery, cur.searchRoot, cur.searchScopeDir || '', true);
        }
      }),
    ];
    return () => offs.forEach((off) => off());
  }, [loadFolder, refreshDrives, scheduleAutoDismiss]);

  // Native OS drag-and-drop (e.g. from Windows Desktop or File Explorer into CleanWin).
  useEffect(() => {
    return onFileDrop((x, y, paths) => {
      if (!paths || paths.length === 0) return;
      const el = document.elementFromPoint(x, y) as HTMLElement | null;
      const targetEl = el?.closest('[data-drop-path]') as HTMLElement | null;
      const explicitDest = targetEl?.getAttribute('data-drop-path') || '';
      const dest = explicitDest || (activeTab.view === 'folder' ? activeTab.path : '');
      if (!dest) {
        showSnack('Open a folder or drop onto a drive/folder in the sidebar to copy files.');
        return;
      }
      showSnack(`Copying ${paths.length} item(s) to ${baseNameOf(dest) || dest}...`);
      void startDropTransfer(dest, paths, false);
    });
  }, [activeTab.view, activeTab.path, showSnack]);

  useEffect(() => {
    // Drop any pending thumbnail jobs from the previous folder immediately.
    void api.cancelPendingThumbnails().catch(() => {});
    setSelected(new Set());
    if (activeTab.view === 'folder') {
      void loadFolder(activeTab.path);
      setSearchDraft('');
    } else if (activeTab.view === 'shellfolder') {
      void loadShellFolder(activeTab.path);
      setSearchDraft('');
    } else if (activeTab.view === 'search') {
      setSearchDraft(activeTab.searchQuery);
    }
  }, [activeTab.id, activeTab.view, activeTab.path, activeTab.searchQuery, loadFolder, loadShellFolder]);

  const navigate = useCallback(
    (view: ViewKind, path = '', searchQuery = '', searchRoot = '', searchScopeDir = '') => {
      setTabs((prev) =>
        prev.map((t) => {
          if (t.id !== activeTab.id) return t;
          const entry = { view, path, searchQuery, searchRoot, searchScopeDir };
          const nextHist = [...t.history.slice(0, t.historyIdx + 1), entry];
          return {
            ...t,
            view,
            path,
            searchQuery,
            searchRoot: searchRoot || (view === 'folder' && path ? driveRootOf(path) : t.searchRoot),
            searchScopeDir: view === 'search' ? searchScopeDir : '',
            history: nextHist,
            historyIdx: nextHist.length - 1,
          };
        })
      );
    },
    [activeTab.id]
  );

  const goBack = () => {
    setTabs((prev) =>
      prev.map((t) => {
        if (t.id !== activeTab.id || t.historyIdx <= 0) return t;
        const ni = t.historyIdx - 1;
        const e = t.history[ni];
        return {
          ...t,
          view: e.view,
          path: e.path,
          searchQuery: e.searchQuery ?? '',
          searchRoot: e.searchRoot ?? t.searchRoot,
          searchScopeDir: e.searchScopeDir ?? '',
          historyIdx: ni,
        };
      })
    );
  };

  const goForward = () => {
    setTabs((prev) =>
      prev.map((t) => {
        if (t.id !== activeTab.id || t.historyIdx >= t.history.length - 1) return t;
        const ni = t.historyIdx + 1;
        const e = t.history[ni];
        return {
          ...t,
          view: e.view,
          path: e.path,
          searchQuery: e.searchQuery ?? '',
          searchRoot: e.searchRoot ?? t.searchRoot,
          searchScopeDir: e.searchScopeDir ?? '',
          historyIdx: ni,
        };
      })
    );
  };

  const goUp = () => {
    if (activeTab.view === 'shellfolder') {
      goBack();
      return;
    }
    if (activeTab.view !== 'folder') return;
    const p = parentDirOf(activeTab.path);
    if (!p) navigate('thispc');
    else navigate('folder', p);
  };

  const triggerIndexRefresh = useCallback(
    async (target: string, modeOrFull: boolean | 'folder' | 'smart' | 'full') => {
      const mode = modeOrFull === true ? 'full' : modeOrFull === false ? 'smart' : modeOrFull;
      try {
        setIndexingMsg(
          mode === 'folder'
            ? `Indexing folder ${target}...`
            : mode === 'full'
            ? `Refreshing full index for ${target}...`
            : `Refreshing index for ${target}...`
        );
        const status =
          mode === 'folder'
            ? await api.refreshFolderIndex(target)
            : mode === 'full'
            ? await api.buildIndex(target)
            : await api.refreshSmartIndex(target);
        if (status === 'already_running') {
          showSnack(`Indexing is already running for ${target}.`);
        } else if (status === 'admin_required') {
          setIndexingMsg('');
          showSnack(`Administrator permission required to index ${target}.`);
        } else if (status === 'skipped') {
          setIndexingMsg('');
          showSnack(`Skipped indexing for ${target} (network drive or transfer in progress).`);
        } else if (status === 'error') {
          setIndexingMsg('');
          showSnack(`Could not start indexing for ${target}.`);
        }
      } catch (e) {
        setIndexingMsg('');
        showSnack(`Index failed: ${String(e)}`);
      }
    },
    [showSnack]
  );

  const executeSearch = useCallback(async (query: string, root: string, liveDir: string, fromAuto = false) => {
    const q = query.trim();
    if (!q) return;
    setSearchLoading(true);
    setSearchMeta((prev) => ({ ...prev, error: '', autoRefreshing: fromAuto ? false : prev.autoRefreshing }));
    try {
      const res = await api.searchDrive(q, root, '', '', liveDir, 300);
      const hits = Array.isArray(res?.hits) ? res.hits : [];
      const total = typeof res?.total_matches === 'number' ? res.total_matches : 0;
      const ms = typeof res?.search_ms === 'number' ? res.search_ms : 0;
      const scopeDir = res?.scope_dir ?? '';
      const shouldAuto = !fromAuto && Boolean(res?.can_auto_refresh) && (Boolean(scopeDir) || total === 0);
      setSearchHits(hits);
      setSearchMeta({
        total,
        ms,
        error: '',
        scope: res?.index_scope ?? 'none',
        scopeDir,
        hasFull: Boolean(res?.has_full_index),
        isOS: Boolean(res?.is_os_drive),
        autoRefreshing: shouldAuto,
      });
      if (shouldAuto) {
        if (scopeDir) {
          void api.refreshFolderIndex(scopeDir);
        } else {
          void api.refreshSmartIndex(root);
        }
      }
    } catch (e) {
      setSearchHits([]);
      setSearchMeta({
        total: 0,
        ms: 0,
        error: String(e),
        scope: 'none',
        scopeDir: '',
        hasFull: false,
        isOS: false,
        autoRefreshing: false,
      });
    } finally {
      setSearchLoading(false);
    }
  }, []);

  executeSearchRef.current = executeSearch;

  const runSearch = async (query: string) => {
    const q = query.trim();
    if (!q) return;
    const rawFolder =
      activeTab.view === 'folder'
        ? activeTab.path
        : activeTab.view === 'search'
        ? activeTab.searchScopeDir || ''
        : '';
    const isSubfolder =
      rawFolder.length > 3 || (rawFolder.length > 0 && !rawFolder.endsWith('\\'));
    const scopeDir = isSubfolder ? rawFolder : '';
    const root =
      activeTab.view === 'folder'
        ? driveRootOf(activeTab.path)
        : activeTab.searchRoot || 'C:\\';
    setSearchHits([]);
    navigate('search', root, q, root, scopeDir);
    await executeSearch(q, root, scopeDir, false);
  };

  const addTab = () => {
    const nt = makeTab('thispc');
    setTabs((prev) => [...prev, nt]);
    setActiveTabId(nt.id);
  };

  const closeTab = (id: string) => {
    setTabs((prev) => {
      if (prev.length === 1) return prev;
      const next = prev.filter((t) => t.id !== id);
      if (activeTabId === id) {
        setActiveTabId(next[next.length - 1].id);
      }
      return next;
    });
  };

  const handleSelect = (path: string, multi: boolean) => {
    setSelected((prev) => {
      if (!multi) return new Set([path]);
      const n = new Set(prev);
      if (n.has(path)) n.delete(path);
      else n.add(path);
      return n;
    });
  };

  const startDropTransfer = async (destFolder: string, sources: string[], move: boolean) => {
    if (!sources.length) return;
    try {
      await api.startTransfer({
        sources,
        dest_dir: destFolder,
        move,
        engine: txEngine,
        conflict: 'skip',
        workers: 0, // Auto-tune: 1 sequential writer on USB/FAT32, 8-16 on NVMe NTFS
        verify: false,
      });
    } catch (e) {
      setDirError(String(e));
    }
  };

  const handlePaste = async () => {
    if (!clipboard || activeTab.view !== 'folder') return;
    await startDropTransfer(activeTab.path, clipboard.paths, clipboard.cut);
    if (clipboard.cut) setClipboard(null);
  };

  const copyPathsToClipboard = (paths: string[]) => {
    void navigator.clipboard?.writeText(paths.join('\n')).catch(() => {});
  };

  const openFileMenu = (e: React.MouseEvent, target: { path: string; name: string; is_dir: boolean }) => {
    const targets = selected.has(target.path) ? Array.from(selected) : [target.path];
    const editable = !target.is_dir && isEditableFile(target.name);
    const items: ContextMenuItem[] = [
      {
        id: 'open',
        label: 'Open',
        shortcut: 'Enter',
        onSelect: () => {
          if (target.is_dir) navigate('folder', target.path);
          else void api.openPath(target.path);
        },
      },
      ...(!target.is_dir
        ? [
            {
              id: 'openwith',
              label: 'Open with...',
              onSelect: () => void api.openWithDialog(target.path),
            },
          ]
        : []),
      ...(editable
        ? [
            {
              id: 'edit',
              label: 'Edit',
              onSelect: () => setEditorPath(target.path),
            },
          ]
        : []),
      {
        id: 'cut',
        label: 'Cut',
        shortcut: 'Ctrl+X',
        dividerBefore: true,
        onSelect: () => setClipboard({ paths: targets, cut: true }),
      },
      {
        id: 'copy',
        label: 'Copy',
        shortcut: 'Ctrl+C',
        onSelect: () => setClipboard({ paths: targets, cut: false }),
      },
      {
        id: 'copypath',
        label: 'Copy as path',
        shortcut: 'Ctrl+Shift+C',
        onSelect: () => copyPathsToClipboard(targets),
      },
      ...(activeTab.view === 'folder' && clipboard
        ? [
            {
              id: 'paste',
              label: 'Paste',
              shortcut: 'Ctrl+V',
              onSelect: () => void handlePaste(),
            },
          ]
        : []),
      {
        id: 'rename',
        label: 'Rename',
        shortcut: 'F2',
        dividerBefore: true,
        disabled: targets.length !== 1,
        onSelect: () => {
          setModalInput(baseNameOf(target.path));
          setModal({ kind: 'rename', path: target.path, current: baseNameOf(target.path) });
        },
      },
      {
        id: 'delete',
        label: 'Delete',
        shortcut: 'Del',
        danger: true,
        onSelect: () => setModal({ kind: 'delete', paths: targets }),
      },
      {
        id: 'reveal',
        label: 'Show in File Explorer',
        dividerBefore: true,
        onSelect: () => void api.revealInExplorer(target.path),
      },
      {
        id: 'props',
        label: 'Properties',
        shortcut: 'Alt+Enter',
        onSelect: () => setPropsPath(target.path),
      },
    ];
    setCtxMenu({ x: e.clientX, y: e.clientY, items });
  };

  const openBgMenu = (e: React.MouseEvent) => {
    if (activeTab.view !== 'folder') return;
    const dir = activeTab.path;
    const items: ContextMenuItem[] = [
      {
        id: 'newfolder',
        label: 'New folder',
        shortcut: 'Ctrl+Shift+N',
        onSelect: () => {
          setModalInput('New folder');
          setModal({ kind: 'newfolder' });
        },
      },
      {
        id: 'paste',
        label: 'Paste',
        shortcut: 'Ctrl+V',
        disabled: !clipboard,
        onSelect: () => void handlePaste(),
      },
      {
        id: 'refresh',
        label: 'Refresh',
        shortcut: 'F5',
        dividerBefore: true,
        onSelect: () => void loadFolder(dir),
      },
      {
        id: 'explorer',
        label: 'Open in File Explorer',
        dividerBefore: true,
        onSelect: () => void api.openInExplorer(dir),
      },
      {
        id: 'terminal',
        label: 'Open in Terminal',
        onSelect: () => void api.openTerminal(dir),
      },
      {
        id: 'props',
        label: 'Properties',
        shortcut: 'Alt+Enter',
        onSelect: () => setPropsPath(dir),
      },
    ];
    setCtxMenu({ x: e.clientX, y: e.clientY, items });
  };

  const openShellItemMenu = (e: React.MouseEvent, item: DirItem) => {
    setCtxMenu({
      x: e.clientX,
      y: e.clientY,
      items: [
        {
          id: 'open',
          label: 'Open',
          onSelect: () => {
            if (item.is_dir) navigate('shellfolder', item.path);
            else void api.openInExplorer(item.path);
          },
        },
        {
          id: 'explorer',
          label: 'Open in File Explorer',
          dividerBefore: true,
          onSelect: () => void api.openInExplorer(activeTab.path),
        },
      ],
    });
  };

  const confirmModal = async () => {
    if (!modal) return;
    const current = modal;
    setModal(null);
    try {
      if (current.kind === 'newfolder' && activeTab.view === 'folder') {
        await api.createFolder(activeTab.path, modalInput);
        await loadFolder(activeTab.path);
      } else if (current.kind === 'rename') {
        await api.renameItem(current.path, modalInput);
        if (activeTab.view === 'folder') await loadFolder(activeTab.path);
      } else if (current.kind === 'delete') {
        const res = await api.deleteItems(current.paths, false);
        setSelected(new Set());
        if (res.errors && Object.keys(res.errors).length > 0) {
          const firstErr = Object.values(res.errors)[0];
          showSnack(`Some items could not be deleted: ${firstErr}`);
        }
        if (activeTab.view === 'folder') await loadFolder(activeTab.path);
      }
    } catch (e) {
      setDirError(String(e));
    }
  };

  // Global keyboard shortcuts matching Windows 11 File Explorer.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (editorPath || propsPath || modal) return;
      const target = e.target as HTMLElement | null;
      const typing = target?.tagName === 'INPUT' || target?.tagName === 'TEXTAREA' || target?.tagName === 'SELECT';
      const k = e.key.toLowerCase();

      if ((e.ctrlKey || e.metaKey) && k === 'k') {
        e.preventDefault();
        searchInputRef.current?.focus();
        searchInputRef.current?.select();
      } else if ((e.ctrlKey || e.metaKey) && k === 'l') {
        e.preventDefault();
        setAddrDraft(activeTab.view === 'folder' ? activeTab.path : '');
        setEditingAddr(true);
      } else if (e.altKey && k === 'd') {
        e.preventDefault();
        setAddrDraft(activeTab.view === 'folder' ? activeTab.path : '');
        setEditingAddr(true);
      } else if (e.altKey && e.key === 'ArrowLeft') {
        e.preventDefault();
        goBack();
      } else if (e.altKey && e.key === 'ArrowRight') {
        e.preventDefault();
        goForward();
      } else if (e.altKey && e.key === 'ArrowUp') {
        e.preventDefault();
        goUp();
      } else if ((e.ctrlKey || e.metaKey) && k === 't') {
        e.preventDefault();
        addTab();
      } else if ((e.ctrlKey || e.metaKey) && k === 'w') {
        e.preventDefault();
        closeTab(activeTab.id);
      } else if (e.key === 'F5') {
        e.preventDefault();
        if (activeTab.view === 'folder') void loadFolder(activeTab.path);
        else if (activeTab.view === 'shellfolder') void loadShellFolder(activeTab.path);
        else void refreshDrives();
      } else if (!typing && (e.ctrlKey || e.metaKey) && e.shiftKey && k === 'n' && activeTab.view === 'folder') {
        e.preventDefault();
        setModalInput('New folder');
        setModal({ kind: 'newfolder' });
      } else if (!typing && (e.ctrlKey || e.metaKey) && e.shiftKey && k === 'c' && selected.size > 0) {
        e.preventDefault();
        copyPathsToClipboard(Array.from(selected));
      } else if (!typing && (e.ctrlKey || e.metaKey) && k === 'a' && activeTab.view === 'folder') {
        e.preventDefault();
        setSelected(new Set(dirItems.map((i) => i.path)));
      } else if (!typing && e.altKey && e.key === 'Enter' && selected.size === 1) {
        e.preventDefault();
        setPropsPath(Array.from(selected)[0]);
      } else if (!typing && e.key === 'Enter' && selected.size === 1 && activeTab.view === 'folder') {
        const p = Array.from(selected)[0];
        const found = dirItems.find((i) => i.path === p);
        if (found) {
          if (found.is_dir) navigate('folder', found.path);
          else void api.openPath(found.path);
        }
      } else if (!typing && e.key === 'F2' && selected.size === 1 && activeTab.view === 'folder') {
        const p = Array.from(selected)[0];
        setModalInput(baseNameOf(p));
        setModal({ kind: 'rename', path: p, current: baseNameOf(p) });
      } else if (!typing && e.key === 'Delete' && selected.size > 0 && activeTab.view === 'folder') {
        setModal({ kind: 'delete', paths: Array.from(selected) });
      } else if (!typing && (e.ctrlKey || e.metaKey) && k === 'c' && selected.size > 0) {
        setClipboard({ paths: Array.from(selected), cut: false });
      } else if (!typing && (e.ctrlKey || e.metaKey) && k === 'x' && selected.size > 0) {
        setClipboard({ paths: Array.from(selected), cut: true });
      } else if (!typing && (e.ctrlKey || e.metaKey) && k === 'v' && clipboard) {
        void handlePaste();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });

  const handleSort = (key: SortKey) => {
    if (sortKey === key) setSortAsc((v) => !v);
    else {
      setSortKey(key);
      setSortAsc(key === 'name' || key === 'type');
    }
  };

  const navDropProps = (destPath: string, key: string) => ({
    onDragOver: (e: React.DragEvent) => {
      if (e.dataTransfer.types.includes('application/x-cleanwin-paths')) {
        e.preventDefault();
        e.dataTransfer.dropEffect = e.shiftKey ? 'move' : 'copy';
        if (dropNavKey !== key) setDropNavKey(key);
      }
    },
    onDragLeave: () => {
      if (dropNavKey === key) setDropNavKey('');
    },
    onDrop: (e: React.DragEvent) => {
      setDropNavKey('');
      const raw = e.dataTransfer.getData('application/x-cleanwin-paths');
      if (!raw) return;
      e.preventDefault();
      try {
        void startDropTransfer(destPath, JSON.parse(raw) as string[], e.shiftKey);
      } catch {
        /* ignore */
      }
    },
  });

  const activeSearchScopeDir =
    activeTab.view === 'folder'
      ? activeTab.path.length > 3 || !activeTab.path.endsWith('\\')
        ? activeTab.path
        : ''
      : activeTab.view === 'search'
      ? activeTab.searchScopeDir || ''
      : '';
  const searchScope =
    activeSearchScopeDir ||
    (activeTab.view === 'folder' ? driveRootOf(activeTab.path) : activeTab.searchRoot || 'C:\\');
  const searchScopeLabel = activeSearchScopeDir ? baseNameOf(activeSearchScopeDir) || activeSearchScopeDir : searchScope;
  const crumbs = activeTab.view === 'folder' ? splitBreadcrumbs(activeTab.path) : [];
  const selectedSize = dirItems
    .filter((i) => selected.has(i.path) && !i.is_dir)
    .reduce((acc, i) => acc + i.size_bytes, 0);

  return (
    <div className="shell">
      {/* Tabbed Windows 11 Title Bar */}
      <header className="tabbar">
        <div className="brand-mark" title="CleanWin Explorer">
          <CleanWinLogo size={20} />
        </div>
        <div className="tabs-scroll">
          {tabs.map((t) => (
            <div
              key={t.id}
              className={`tab${t.id === activeTab.id ? ' active' : ''}`}
              onClick={() => setActiveTabId(t.id)}
            >
              {t.view === 'thispc' ? (
                <ComputerIcon size={14} />
              ) : t.view === 'folder' || t.view === 'shellfolder' ? (
                <FolderIcon size={14} />
              ) : (
                <NavIcon kind={t.view} size={14} />
              )}
              <span className="tab-title">{tabTitle(t, drives, shellDevices)}</span>
              {tabs.length > 1 && (
                <button
                  className="tab-close"
                  aria-label="Close tab"
                  onClick={(e) => {
                    e.stopPropagation();
                    closeTab(t.id);
                  }}
                >
                  <CloseIcon />
                </button>
              )}
            </div>
          ))}
          <button className="tab-add" aria-label="New tab" onClick={addTab}>
            <PlusIcon />
          </button>
        </div>
        <div className="win-controls">
          <button className="win-btn" aria-label="Minimize" onClick={() => void api.minimize()}><MinIcon /></button>
          <button className="win-btn" aria-label="Maximize" onClick={() => void api.toggleMaximize()}><MaxIcon /></button>
          <button className="win-btn close" aria-label="Close" onClick={() => void api.close()}><CloseIcon /></button>
        </div>
      </header>

      {/* Command Bar */}
      <div className="cmdbar">
        <button
          className="cmd-btn"
          disabled={activeTab.view !== 'folder'}
          onClick={() => {
            setModalInput('New folder');
            setModal({ kind: 'newfolder' });
          }}
        >
          <PlusIcon /> New folder
        </button>
        <div className="cmd-sep" />
        <button
          className="cmd-btn"
          title="Cut (Ctrl+X)"
          disabled={selected.size === 0 || activeTab.view === 'shellfolder'}
          onClick={() => setClipboard({ paths: Array.from(selected), cut: true })}
        >
          <CutIcon />
        </button>
        <button
          className="cmd-btn"
          title="Copy (Ctrl+C)"
          disabled={selected.size === 0 || activeTab.view === 'shellfolder'}
          onClick={() => setClipboard({ paths: Array.from(selected), cut: false })}
        >
          <CopyIcon />
        </button>
        <button
          className="cmd-btn"
          title="Paste (Ctrl+V)"
          disabled={!clipboard || activeTab.view !== 'folder'}
          onClick={() => void handlePaste()}
        >
          <PasteIcon />
        </button>
        <button
          className="cmd-btn"
          title="Rename (F2)"
          disabled={selected.size !== 1 || activeTab.view !== 'folder'}
          onClick={() => {
            const p = Array.from(selected)[0];
            setModalInput(baseNameOf(p));
            setModal({ kind: 'rename', path: p, current: baseNameOf(p) });
          }}
        >
          <RenameIcon />
        </button>
        <button
          className="cmd-btn danger"
          title="Move to Recycle Bin (Delete)"
          disabled={selected.size === 0 || activeTab.view !== 'folder'}
          onClick={() => setModal({ kind: 'delete', paths: Array.from(selected) })}
        >
          <TrashIcon />
        </button>
        <div className="cmd-spacer" />
        <div className="segmented" title="Switch Details / Grid view">
          <button
            className={`seg-btn${viewMode === 'details' ? ' active' : ''}`}
            onClick={() => applyViewMode('details')}
            aria-label="Details view"
          >
            ☰
          </button>
          <button
            className={`seg-btn${viewMode !== 'details' ? ' active' : ''}`}
            onClick={() => applyViewMode('lg')}
            aria-label="Grid view"
          >
            ⊞
          </button>
        </div>
        <button
          className="cmd-btn outlined"
          onClick={(e) => {
            e.stopPropagation();
            setViewMenuOpen((v) => !v);
          }}
        >
          {VIEW_MODES.find((v) => v.id === viewMode)?.label ?? 'View'} ▾
        </button>
        <button
          className={`cmd-btn${showDetails ? ' tonal' : ''}`}
          onClick={() => setShowDetails((v) => !v)}
        >
          Details
        </button>
        <div className="cmd-sep" />
        <span className="muted" style={{ fontSize: 11.5, marginRight: 4 }}>Engine:</span>
        <select
          className="cmd-select"
          value={txEngine}
          onChange={(e) => setTxEngine(e.target.value as 'win32' | 'robocopy')}
        >
          <option value="win32">Win32 Parallel</option>
          <option value="robocopy">Robocopy MT</option>
        </select>
      </div>

      {/* Address & Search Bar */}
      <div className="addrbar">
        <button className="nav-icon-btn" aria-label="Back" disabled={activeTab.historyIdx <= 0} onClick={goBack}>
          <BackIcon />
        </button>
        <button
          className="nav-icon-btn"
          aria-label="Forward"
          disabled={activeTab.historyIdx >= activeTab.history.length - 1}
          onClick={goForward}
        >
          <ForwardIcon />
        </button>
        <button
          className="nav-icon-btn"
          aria-label="Up"
          disabled={activeTab.view !== 'folder' && activeTab.view !== 'shellfolder'}
          onClick={goUp}
        >
          <UpIcon />
        </button>
        <button
          className="nav-icon-btn"
          aria-label="Refresh"
          onClick={() => {
            if (activeTab.view === 'folder') void loadFolder(activeTab.path);
            else if (activeTab.view === 'shellfolder') void loadShellFolder(activeTab.path);
            else void refreshDrives();
          }}
        >
          <RefreshIcon />
        </button>

        <div
          className="breadcrumb-box"
          onClick={() => {
            if (!editingAddr) {
              setAddrDraft(activeTab.view === 'folder' ? activeTab.path : '');
              setEditingAddr(true);
            }
          }}
        >
          {editingAddr ? (
            <input
              autoFocus
              className="addr-input"
              value={addrDraft}
              onChange={(e) => setAddrDraft(e.target.value)}
              onBlur={() => setEditingAddr(false)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  const val = addrDraft.trim();
                  setEditingAddr(false);
                  if (!val || val.toLowerCase() === 'this pc') navigate('thispc');
                  else navigate('folder', val);
                } else if (e.key === 'Escape') {
                  setEditingAddr(false);
                }
              }}
            />
          ) : (
            <>
              <button
                className="crumb-btn"
                onClick={(e) => {
                  e.stopPropagation();
                  navigate('thispc');
                }}
              >
                <ComputerIcon size={13} />
                <span>{activeTab.view === 'thispc' ? 'This PC' : tabTitle(activeTab, drives, shellDevices)}</span>
              </button>
              {activeTab.view === 'folder' &&
                crumbs.map((c) => (
                  <React.Fragment key={c.path}>
                    <span className="crumb-sep"><ChevronRightIcon /></span>
                    <button
                      className="crumb-btn"
                      onClick={(e) => {
                        e.stopPropagation();
                        navigate('folder', c.path);
                      }}
                    >
                      {c.label}
                    </button>
                  </React.Fragment>
                ))}
            </>
          )}
        </div>

        <form
          className="search-box"
          onSubmit={(e) => {
            e.preventDefault();
            void runSearch(searchDraft);
          }}
        >
          <SearchIcon />
          <input
            ref={searchInputRef}
            className="search-input"
            placeholder={`Search ${searchScopeLabel}`}
            title={`Search in ${searchScope}`}
            value={searchDraft}
            onChange={(e) => setSearchDraft(e.target.value)}
          />
          {searchDraft && (
            <button
              type="button"
              className="search-clear"
              aria-label="Clear search"
              onClick={() => setSearchDraft('')}
            >
              <CloseIcon />
            </button>
          )}
        </form>
      </div>

      {/* Main Workspace */}
      <div className="workspace">
        <aside className="sidebar">
          <button
            className={`nav-item${activeTab.view === 'thispc' ? ' active' : ''}`}
            onClick={() => navigate('thispc')}
          >
            <ComputerIcon size={16} />
            <span className="nav-label">This PC</span>
          </button>

          {(info?.quick_folders ?? []).length > 0 && (
            <>
              <div className="nav-section">Quick access</div>
              {info!.quick_folders.map((q) => (
                <button
                  key={q.path}
                  className={`nav-item${activeTab.view === 'folder' && activeTab.path.toLowerCase() === q.path.toLowerCase() ? ' active' : ''}${dropNavKey === q.path ? ' drop-target' : ''}`}
                  onClick={() => navigate('folder', q.path)}
                  data-drop-path={q.path}
                  {...navDropProps(q.path, q.path)}
                >
                  <NavIcon kind={q.kind} size={15} />
                  <span className="nav-label">{q.label}</span>
                </button>
              ))}
            </>
          )}

          <div className="nav-section">Drives</div>
          {drives.map((d) => (
            <button
              key={d.root}
              className={`nav-item${activeTab.view === 'folder' && activeTab.path.toLowerCase() === d.root.toLowerCase() ? ' active' : ''}${dropNavKey === d.root ? ' drop-target' : ''}`}
              onClick={() => navigate('folder', d.root)}
              data-drop-path={d.root}
              {...navDropProps(d.root, d.root)}
            >
              <DriveMiniIcon size={15} />
              <span className="nav-label">{d.label} ({d.letter}:)</span>
            </button>
          ))}

          {shellDevices.filter((s) => s.kind === 'phone').length > 0 && (
            <>
              <div className="nav-section">Devices</div>
              {shellDevices
                .filter((s) => s.kind === 'phone')
                .map((s) => (
                  <button
                    key={s.path}
                    className={`nav-item${activeTab.view === 'shellfolder' && activeTab.path === s.path ? ' active' : ''}`}
                    onClick={() => navigate('shellfolder', s.path)}
                  >
                    <PhoneIcon size={15} />
                    <span className="nav-label">{s.name}</span>
                  </button>
                ))}
            </>
          )}

          <div className="nav-divider" />
          <div className="nav-section">Tools</div>
          {(
            [
              ['cleanup', 'Clean Up'],
              ['apps', 'Apps'],
              ['projects', 'Project Bloat'],
              ['dupes', 'Duplicates'],
              ['categories', 'Categories'],
              ['tidy', 'Tidy'],
            ] as [ViewKind, string][]
          ).map(([kind, label]) => (
            <button
              key={kind}
              className={`nav-item${activeTab.view === kind ? ' active' : ''}`}
              onClick={() => navigate(kind)}
            >
              <NavIcon kind={kind} size={15} />
              <span className="nav-label">{label}</span>
            </button>
          ))}
        </aside>

        <main className="content">
          {activeTab.view === 'thispc' && (
            <div className="content-scroll">
              <div className="section-header">
                <span>Devices and drives</span>
                <span className="count">{drivesLoaded ? `(${drives.length})` : 'Loading...'}</span>
              </div>
              <div className="drives-grid">
                {!drivesLoaded && drives.length === 0 &&
                  [0, 1].map((i) => (
                    <div className="skel-card" key={`skel-${i}`} aria-hidden="true">
                      <div className="skel-block" style={{ width: 42, height: 34, flexShrink: 0 }} />
                      <div style={{ flex: 1, display: 'flex', flexDirection: 'column', gap: 8 }}>
                        <div className="skel-block" style={{ width: '58%', height: 14 }} />
                        <div className="skel-block" style={{ width: '100%', height: 6, borderRadius: 999 }} />
                        <div className="skel-block" style={{ width: '72%', height: 11 }} />
                      </div>
                    </div>
                  ))}
                {drives.map((d) => {
                  const crit = d.used_pct >= 88;
                  const isNet = d.drive_type.toLowerCase().includes('network');
                  const disconnected = d.drive_type === 'Disconnected Network Drive';
                  return (
                    <div
                      key={d.root}
                      className="drive-card"
                      onClick={(e) => {
                        if ((e.target as HTMLElement).tagName !== 'BUTTON') {
                          navigate('folder', d.root);
                        }
                      }}
                      onContextMenu={(e) => {
                        e.preventDefault();
                        setCtxMenu({
                          x: e.clientX,
                          y: e.clientY,
                          items: [
                            { id: 'open', label: 'Open', onSelect: () => navigate('folder', d.root) },
                            { id: 'explorer', label: 'Open in File Explorer', onSelect: () => void api.openInExplorer(d.root) },
                            ...(!disconnected
                              ? [
                                  {
                                    id: 'index',
                                    label: d.indexed ? 'Refresh search index' : 'Build search index',
                                    onSelect: () => void api.buildIndex(d.root),
                                  },
                                ]
                              : []),
                            { id: 'props', label: 'Properties', dividerBefore: true, onSelect: () => setPropsPath(d.root) },
                          ],
                        });
                      }}
                    >
                      {isNet ? <NetworkDriveIcon disconnected={disconnected} /> : <DriveIcon critical={crit} />}
                      <div className="drive-meta">
                        <div className="drive-title">{d.label} ({d.letter}:)</div>
                        {disconnected ? (
                          <div className="drive-sub">Disconnected network drive</div>
                        ) : (
                          <>
                            <div className="drive-bar-track">
                              <div
                                className={`drive-bar-fill${crit ? ' critical' : ''}`}
                                style={{ width: `${Math.min(100, d.used_pct)}%` }}
                              />
                            </div>
                            <div className="drive-sub">
                              {formatBytes(d.free_bytes)} free of {formatBytes(d.total_bytes)}
                            </div>
                            <div className="drive-index-row">
                              <span>
                                {d.indexed
                                  ? `${formatRelativeTime(d.index_built_at)} (${d.index_files.toLocaleString()} files)`
                                  : d.smart_indexed
                                  ? `${d.smart_index_scope === 'personal' ? 'Personal folders' : 'Smart index'} (${(d.smart_index_files ?? 0).toLocaleString()} items)`
                                  : 'Preparing smart index...'}
                              </span>
                              <button
                                className="inline-link"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  void triggerIndexRefresh(d.root, true);
                                }}
                              >
                                {d.indexed ? 'Refresh' : 'Full index'}
                              </button>
                            </div>
                          </>
                        )}
                      </div>
                    </div>
                  );
                })}
              </div>

              {shellDevices.length > 0 && (
                <>
                  <div className="section-header">
                    <span>Portable devices and network locations</span>
                    <span className="count">({shellDevices.length})</span>
                  </div>
                  <div className="drives-grid">
                    {shellDevices.map((dev) => (
                      <div
                        key={dev.path}
                        className="drive-card"
                        onClick={() => {
                          if (dev.open_local) navigate('folder', dev.path);
                          else navigate('shellfolder', dev.path);
                        }}
                        onContextMenu={(e) => {
                          e.preventDefault();
                          setCtxMenu({
                            x: e.clientX,
                            y: e.clientY,
                            items: [
                              {
                                id: 'open',
                                label: 'Open',
                                onSelect: () => {
                                  if (dev.open_local) navigate('folder', dev.path);
                                  else navigate('shellfolder', dev.path);
                                },
                              },
                              {
                                id: 'explorer',
                                label: 'Open in File Explorer',
                                onSelect: () => void api.openInExplorer(dev.path),
                              },
                            ],
                          });
                        }}
                      >
                        {dev.kind === 'phone' ? (
                          <PhoneIcon />
                        ) : dev.kind === 'network' ? (
                          <NetworkDriveIcon />
                        ) : (
                          <FolderIcon size={34} />
                        )}
                        <div className="drive-meta">
                          <div className="drive-title">{dev.name}</div>
                          <div className="drive-sub">{dev.type}</div>
                          <div className="drive-index-row">
                            <span>{dev.kind === 'phone' ? 'MTP / Portable device' : dev.open_local ? 'Local folder' : 'Shell location'}</span>
                            <button
                              className="inline-link"
                              onClick={(e) => {
                                e.stopPropagation();
                                void api.openInExplorer(dev.path);
                              }}
                            >
                              Explorer
                            </button>
                          </div>
                        </div>
                      </div>
                    ))}
                  </div>
                </>
              )}

              {bloat && (
                <>
                  <div className="section-header"><span>Storage health</span></div>
                  <div className="health-strip">
                    <div className="health-item">
                      <span className="health-label">Safe to clean</span>
                      <span className="health-val safe">{formatBytes(bloat.safe_bytes)}</span>
                    </div>
                    <div className="health-item">
                      <span className="health-label">Caches</span>
                      <span className="health-val cache">{formatBytes(bloat.cache_bytes)}</span>
                    </div>
                    <div className="health-item">
                      <span className="health-label">Review</span>
                      <span className="health-val review">{formatBytes(bloat.review_bytes)}</span>
                    </div>
                    <div className="cmd-spacer" />
                    <button className="cmd-btn primary" onClick={() => navigate('cleanup')}>
                      Open Clean Up
                    </button>
                  </div>
                </>
              )}
            </div>
          )}

          {activeTab.view === 'folder' &&
            (dirError ? (
              dirError.includes('ADMIN_REQUIRED:') ? (
                <div className="content-scroll">
                  <div className="admin-gate">
                    <div className="admin-gate-icon">
                      <svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8">
                        <path d="M12 3L4 6.5v5.2c0 4.8 3.4 9.1 8 10.3 4.6-1.2 8-5.5 8-10.3V6.5L12 3Z" />
                        <path d="M12 8v4M12 15.5h.01" strokeLinecap="round" />
                      </svg>
                    </div>
                    <h3>Administrator access required</h3>
                    <p>{dirError.replace(/^.*ADMIN_REQUIRED:\s*/, '')}</p>
                    <div style={{ display: 'flex', gap: 10, justifyContent: 'center' }}>
                      <button className="cmd-btn outlined" onClick={goBack}>Go back</button>
                      <button
                        className="cmd-btn primary"
                        onClick={() => void api.relaunchAsAdmin().catch((e) => showSnack(String(e)))}
                      >
                        Restart as Administrator
                      </button>
                    </div>
                  </div>
                </div>
              ) : (
                <div className="empty-state">
                  <h3>Cannot open folder</h3>
                  <p>{dirError}</p>
                </div>
              )
            ) : viewMode === 'details' ? (
              <FolderTable
                items={dirItems}
                selected={selected}
                sortKey={sortKey}
                sortAsc={sortAsc}
                onSort={handleSort}
                onSelect={handleSelect}
                onOpen={(item) => {
                  if (item.is_dir) navigate('folder', item.path);
                  else void api.openPath(item.path);
                }}
                onItemContextMenu={openFileMenu}
                onBgContextMenu={openBgMenu}
                onDropOnFolder={(dest, srcs, mv) => void startDropTransfer(dest, srcs, mv)}
              />
            ) : (
              <FileGridView
                items={dirItems}
                viewMode={viewMode}
                zoomPx={zoomPx}
                elevated={Boolean(info?.elevated)}
                selected={selected}
                sortKey={sortKey}
                sortAsc={sortAsc}
                onSelect={handleSelect}
                onOpen={(item) => {
                  if (item.is_dir) navigate('folder', item.path);
                  else void api.openPath(item.path);
                }}
                onItemContextMenu={openFileMenu}
                onBgContextMenu={openBgMenu}
                onDropOnFolder={(dest, srcs, mv) => void startDropTransfer(dest, srcs, mv)}
                onZoomDelta={(d) => applyZoom(zoomPx + d)}
              />
            ))}

          {activeTab.view === 'shellfolder' &&
            (dirLoading ? (
              <div className="empty-state"><p>Reading device storage...</p></div>
            ) : dirError ? (
              <div className="empty-state">
                <h3>Cannot read device storage</h3>
                <p>{dirError}</p>
                <button className="cmd-btn primary" onClick={() => void api.openInExplorer(activeTab.path)}>
                  Open in File Explorer
                </button>
              </div>
            ) : (
              <>
                <div style={{ padding: '7px 16px', fontSize: 12, color: 'var(--text-secondary)', borderBottom: '1px solid var(--border-subtle)', display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                  <span>Portable device storage (read/browse — open in File Explorer for MTP edits)</span>
                  <button className="inline-link" onClick={() => void api.openInExplorer(activeTab.path)}>Open in File Explorer</button>
                </div>
                <FolderTable
                  items={dirItems}
                  selected={selected}
                  sortKey={sortKey}
                  sortAsc={sortAsc}
                  onSort={handleSort}
                  onSelect={handleSelect}
                  readOnly
                  onOpen={(item) => {
                    if (item.is_dir) navigate('shellfolder', item.path);
                    else void api.openInExplorer(activeTab.path);
                  }}
                  onItemContextMenu={openShellItemMenu}
                />
              </>
            ))}

          {activeTab.view === 'search' &&
            (searchMeta.error ? (
              <div className="empty-state">
                <h3>Index needed for instant search</h3>
                <p>{searchMeta.error}</p>
                <div style={{ display: 'flex', gap: 10, justifyContent: 'center' }}>
                  <button className="cmd-btn outlined" onClick={() => void api.refreshSmartIndex(activeTab.searchRoot)}>
                    Quick smart index
                  </button>
                  <button className="cmd-btn primary" onClick={() => void api.buildIndex(activeTab.searchRoot)}>
                    Build full index for {activeTab.searchRoot}
                  </button>
                </div>
              </div>
            ) : (
              <>
                <div className="search-header-bar">
                  <span>
                    {searchLoading
                      ? `Searching "${activeTab.searchQuery}"...`
                      : `${searchMeta.total.toLocaleString()} matches for `}
                    {!searchLoading && <strong>{activeTab.searchQuery}</strong>}
                    {!searchLoading &&
                      (searchMeta.scopeDir
                        ? ` in ${baseNameOf(searchMeta.scopeDir) || searchMeta.scopeDir} (${searchMeta.ms.toFixed(1)} ms)`
                        : ` under ${activeTab.searchRoot} (${searchMeta.ms.toFixed(1)} ms)`)}
                    {!searchLoading && searchMeta.scope !== 'none' && (
                      <span className="scope-pill" title={searchMeta.scopeDir || activeTab.searchRoot}>
                        {searchMeta.scope === 'folder'
                          ? 'This folder'
                          : searchMeta.scope === 'personal'
                          ? 'Personal folders'
                          : searchMeta.scope === 'smart'
                          ? 'Smart index'
                          : searchMeta.scope === 'full'
                          ? 'Full index'
                          : searchMeta.scope === 'live'
                          ? 'Live folder'
                          : 'Full + Smart'}
                      </span>
                    )}
                  </span>
                  <span style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
                    <button
                      className="inline-link"
                      onClick={() =>
                        void triggerIndexRefresh(
                          searchMeta.scopeDir || activeTab.searchRoot,
                          searchMeta.scopeDir ? 'folder' : searchMeta.hasFull ? 'full' : 'smart'
                        )
                      }
                    >
                      {searchMeta.scopeDir ? 'Refresh folder' : 'Refresh index'}
                    </button>
                    {searchMeta.scopeDir ? (
                      <button
                        className="inline-link"
                        onClick={() => {
                          navigate('search', activeTab.searchRoot, activeTab.searchQuery, activeTab.searchRoot, '');
                          void executeSearch(activeTab.searchQuery, activeTab.searchRoot, '', false);
                        }}
                      >
                        Search all of {activeTab.searchRoot}
                      </button>
                    ) : (
                      !searchMeta.hasFull && (
                        <button
                          className="inline-link"
                          onClick={() => void triggerIndexRefresh(activeTab.searchRoot, 'full')}
                        >
                          {searchMeta.isOS ? 'Search full C:\\' : 'Full index'}
                        </button>
                      )
                    )}
                  </span>
                </div>
                {(indexingMsg || searchMeta.autoRefreshing) && (
                  <div className="index-banner">
                    <span style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
                      <span className="index-spinner" aria-hidden="true" />
                      <span>
                        {indexingMsg ||
                          `Indexing ${searchMeta.scopeDir || activeTab.searchRoot} in the background...`}
                      </span>
                    </span>
                    <button className="inline-link" onClick={() => void api.cancelIndexing()}>
                      Cancel
                    </button>
                  </div>
                )}
                {searchLoading ? (
                  <div style={{ paddingTop: 8 }} aria-label="Searching">
                    {[0, 1, 2, 3, 4, 5].map((i) => (
                      <div className="skel-block skel-row" key={`sr-${i}`} />
                    ))}
                  </div>
                ) : searchHits.length === 0 ? (
                  <div className="empty-state">
                    <h3>{searchMeta.autoRefreshing || indexingMsg ? 'Searching for files...' : 'No matches found'}</h3>
                    <p>
                      {searchMeta.autoRefreshing || indexingMsg
                        ? `Indexing ${searchMeta.scopeDir || activeTab.searchRoot} — results will update automatically when done.`
                        : `Nothing matched "${activeTab.searchQuery}" in ${searchMeta.scopeDir || activeTab.searchRoot}.`}
                    </p>
                    <div style={{ display: 'flex', gap: 10, justifyContent: 'center' }}>
                      <button
                        className="cmd-btn primary"
                        disabled={Boolean(indexingMsg) || searchMeta.autoRefreshing}
                        onClick={() =>
                          void triggerIndexRefresh(
                            searchMeta.scopeDir || activeTab.searchRoot,
                            searchMeta.scopeDir ? 'folder' : searchMeta.hasFull ? 'full' : 'smart'
                          )
                        }
                      >
                        {indexingMsg || searchMeta.autoRefreshing
                          ? 'Indexing...'
                          : searchMeta.scopeDir
                          ? 'Refresh folder'
                          : 'Refresh index'}
                      </button>
                      {searchMeta.scopeDir ? (
                        <button
                          className="cmd-btn outlined"
                          onClick={() => {
                            navigate('search', activeTab.searchRoot, activeTab.searchQuery, activeTab.searchRoot, '');
                            void executeSearch(activeTab.searchQuery, activeTab.searchRoot, '', false);
                          }}
                        >
                          Search all of {activeTab.searchRoot}
                        </button>
                      ) : (
                        !searchMeta.hasFull && (
                          <button
                            className="cmd-btn outlined"
                            onClick={() => void triggerIndexRefresh(activeTab.searchRoot, 'full')}
                          >
                            {searchMeta.isOS ? 'Build full C:\\ index' : 'Build full index'}
                          </button>
                        )
                      )}
                    </div>
                  </div>
                ) : (
                  <SearchTable
                    hits={searchHits}
                    selected={selected}
                    onSelect={handleSelect}
                    onOpenHit={(hit) => {
                      if (hit.is_dir) navigate('folder', hit.path);
                      else void api.openPath(hit.path);
                    }}
                    onHitContextMenu={(e, hit) => openFileMenu(e, { path: hit.path, name: hit.name, is_dir: hit.is_dir })}
                  />
                )}
              </>
            ))}

          {activeTab.view === 'cleanup' && (
            <CleanUpView onDone={() => void api.scanQuickBloat().then(setBloat).catch(() => {})} />
          )}
          {activeTab.view === 'apps' && <AppsView drives={drives} onOpenPath={(p) => navigate('folder', p)} />}
          {activeTab.view === 'projects' && (
            <ProjectsView
              drives={drives}
              onOpenPath={(p) => navigate('folder', p)}
              onDelete={(p) => setModal({ kind: 'delete', paths: [p] })}
            />
          )}
          {activeTab.view === 'dupes' && <DupesView drives={drives} onReveal={(p) => void api.revealInExplorer(p)} />}
          {activeTab.view === 'categories' && <CategoriesView drives={drives} />}
          {activeTab.view === 'tidy' && <TidyView drives={drives} onReveal={(p) => void api.revealInExplorer(p)} />}
        </main>
        {showDetails && (activeTab.view === 'folder' || activeTab.view === 'shellfolder') && !dirError && (
          <DetailsPane
            item={selected.size === 1 ? dirItems.find((i) => selected.has(i.path)) ?? null : null}
            readOnly={activeTab.view === 'shellfolder'}
            onOpen={(item) => {
              if (activeTab.view === 'shellfolder') {
                if (item.is_dir) navigate('shellfolder', item.path);
                else void api.openInExplorer(activeTab.path);
              } else if (item.is_dir) {
                navigate('folder', item.path);
              } else {
                void api.openPath(item.path);
              }
            }}
          />
        )}
      </div>

      {/* Collapsible Transfer Notification Drawer (1 visible by default + Show more) */}
      {transfers.length > 0 && (() => {
        const primary =
          transfers.find((t) => !t.done) ??
          transfers.find((t) => Boolean(t.error)) ??
          transfers[0];
        const expanded = showAllTransfers && transfers.length > 1;
        const visibleList = expanded ? transfers : [primary];
        const hiddenCount = transfers.length - visibleList.length;
        const hasDone = transfers.some((t) => t.done);
        return (
          <div className="transfer-drawer">
            {transfers.length > 1 && (
              <div className="tx-summary-bar">
                <span>
                  {expanded
                    ? `Showing all ${transfers.length} transfers`
                    : `Showing 1 of ${transfers.length} transfers`}
                </span>
                <span className="tx-actions">
                  {expanded && hasDone && (
                    <button
                      className="inline-link"
                      onClick={() => {
                        transfers.filter((t) => t.done).forEach((t) => dismissTransfer(t.id));
                      }}
                    >
                      Clear done
                    </button>
                  )}
                  <button
                    className="inline-link"
                    onClick={() => setShowAllTransfers((v) => !v)}
                  >
                    {expanded ? 'Show less' : `Show more (+${hiddenCount})`}
                  </button>
                </span>
              </div>
            )}
            {visibleList.map((tx) => {
              const pct = tx.total_bytes > 0 ? Math.min(100, (tx.bytes_done * 100) / tx.total_bytes) : tx.done ? 100 : 0;
              return (
                <div className="tx-row" key={tx.id}>
                  <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                    {tx.done
                      ? tx.cancelled
                        ? `Cancelled: ${tx.label}`
                        : tx.error
                        ? `Error: ${tx.label}`
                        : `Done (${tx.mode}): ${tx.label}`
                      : `${tx.label} → ${baseNameOf(tx.dst)}`}
                  </span>
                  <div className="tx-bar-track">
                    <div className={`tx-bar-fill${tx.error ? ' error' : ''}`} style={{ width: `${pct}%` }} />
                  </div>
                  <span style={{ color: 'var(--text-secondary)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                    {tx.done
                      ? tx.error ?? `${formatBytes(tx.bytes_done)} at ${formatBytes(tx.bytes_per_sec)}/s`
                      : `${formatBytes(tx.bytes_per_sec)}/s, ${formatETA(tx.eta_sec)}`}
                  </span>
                  <span className="tx-actions">
                    {tx.done ? (
                      <button
                        className="inline-link"
                        title={tx.error ? 'Dismiss error' : 'Auto-dismisses shortly'}
                        onClick={() => dismissTransfer(tx.id)}
                      >
                        Dismiss
                      </button>
                    ) : (
                      <button
                        className="inline-link"
                        style={{ color: 'var(--danger)' }}
                        onClick={() => void api.cancelTransfer(tx.id)}
                      >
                        Cancel
                      </button>
                    )}
                  </span>
                </div>
              );
            })}
          </div>
        );
      })()}

      {/* Status Bar */}
      <footer className="statusbar">
        <div className="status-left">
          {(activeTab.view === 'folder' || activeTab.view === 'shellfolder') && (
            <>
              <span>{dirItems.length.toLocaleString()} items</span>
              {selected.size > 0 && (
                <span>
                  {selected.size} selected{selectedSize > 0 ? ` (${formatBytes(selectedSize)})` : ''}
                </span>
              )}
            </>
          )}
          {activeTab.view === 'thispc' && (
            <span>{drives.length} drives, {shellDevices.length} devices</span>
          )}
          {clipboard && <span>Clipboard: {clipboard.paths.length} ({clipboard.cut ? 'cut' : 'copy'})</span>}
          {indexingMsg && (
            <span style={{ color: 'var(--accent)', display: 'inline-flex', alignItems: 'center', gap: 6 }}>
              <span className="index-spinner" aria-hidden="true" />
              <span>{indexingMsg}</span>
              <button className="inline-link" style={{ fontSize: 11 }} onClick={() => void api.cancelIndexing()}>
                Cancel
              </button>
            </span>
          )}
        </div>
        <div className="status-right">
          {(activeTab.view === 'folder' || activeTab.view === 'shellfolder') && (
            <div className="zoom-bar" title="Zoom icons (or Ctrl + Scroll)">
              <span>Zoom</span>
              <input
                type="range"
                min={40}
                max={136}
                value={zoomPx}
                onChange={(e) => applyZoom(Number(e.target.value))}
              />
              <span>{Math.round((zoomPx / 88) * 100)}%</span>
            </div>
          )}
          <span>{info?.elevated ? 'Administrator ($MFT ready)' : 'Standard mode'}</span>
          <button
            className="inline-link"
            style={{ color: 'var(--text-secondary)', display: 'inline-flex', alignItems: 'center', gap: 4 }}
            onClick={() => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))}
          >
            <SunMoonIcon /> {theme === 'dark' ? 'Dark' : 'Light'}
          </button>
        </div>
      </footer>

      {viewMenuOpen && (
        <div
          className="ctx-menu"
          style={{ top: 92, right: 160, width: 210 }}
          onMouseLeave={() => setViewMenuOpen(false)}
        >
          {VIEW_MODES.map((m) => (
            <button
              key={m.id}
              className={`ctx-item${viewMode === m.id ? ' active' : ''}`}
              onClick={() => applyViewMode(m.id)}
            >
              <span>{m.label}</span>
              {viewMode === m.id && <span>✓</span>}
            </button>
          ))}
        </div>
      )}

      {snackbar && <div className="snackbar">{snackbar}</div>}

      {ctxMenu && (
        <ContextMenu x={ctxMenu.x} y={ctxMenu.y} items={ctxMenu.items} onClose={() => setCtxMenu(null)} />
      )}

      {editorPath && (
        <EditorModal
          path={editorPath}
          onClose={() => setEditorPath(null)}
          onSaved={() => {
            if (activeTab.view === 'folder') void loadFolder(activeTab.path);
          }}
        />
      )}

      {propsPath && <PropertiesModal path={propsPath} onClose={() => setPropsPath(null)} />}

      {/* Modal Dialogs */}
      {modal && (
        <div className="modal-backdrop">
          <div className="modal">
            {modal.kind === 'newfolder' && (
              <>
                <h3>New folder</h3>
                <input
                  autoFocus
                  className="modal-input"
                  value={modalInput}
                  onChange={(e) => setModalInput(e.target.value)}
                  onKeyDown={(e) => e.key === 'Enter' && void confirmModal()}
                />
              </>
            )}
            {modal.kind === 'rename' && (
              <>
                <h3>Rename</h3>
                <input
                  autoFocus
                  className="modal-input"
                  value={modalInput}
                  onChange={(e) => setModalInput(e.target.value)}
                  onKeyDown={(e) => e.key === 'Enter' && void confirmModal()}
                />
              </>
            )}
            {modal.kind === 'delete' && (
              <>
                <h3>Move to Recycle Bin?</h3>
                <p>
                  Move {modal.paths.length} selected item(s) to the Windows Recycle Bin? Protected OS and personal
                  folder roots are automatically blocked.
                </p>
              </>
            )}
            <div className="modal-actions">
              <button className="cmd-btn" onClick={() => setModal(null)}>Cancel</button>
              <button
                className={`cmd-btn${modal.kind === 'delete' ? ' danger' : ' primary'}`}
                onClick={() => void confirmModal()}
              >
                {modal.kind === 'delete' ? 'Move to Recycle Bin' : 'Confirm'}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
