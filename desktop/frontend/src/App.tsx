import React, { useCallback, useEffect, useRef, useState } from 'react';
import { api, onEvent } from './api';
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
  PasteIcon,
  PlusIcon,
  RefreshIcon,
  RenameIcon,
  SearchIcon,
  SunMoonIcon,
  TrashIcon,
  UpIcon,
} from './icons';
import { FolderTable, SearchTable, SortKey } from './components/VirtualList';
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
  TabState,
  TransferEvent,
  ViewKind,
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

function tabTitle(t: TabState, drives: DriveInfo[]): string {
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
    case 'folder': {
      const rootMatch = drives.find((d) => d.root.toLowerCase() === t.path.toLowerCase());
      if (rootMatch) return `${rootMatch.label} (${rootMatch.letter}:)`;
      return baseNameOf(t.path) || 'Folder';
    }
  }
}

export const App: React.FC = () => {
  const [info, setInfo] = useState<AppInfo | null>(null);
  const [theme, setTheme] = useState<'dark' | 'light'>('dark');
  const [drives, setDrives] = useState<DriveInfo[]>([]);
  const [bloat, setBloat] = useState<QuickBloatSummary | null>(null);

  const [tabs, setTabs] = useState<TabState[]>(() => [makeTab('thispc')]);
  const [activeTabId, setActiveTabId] = useState<string>(() => tabs[0]?.id ?? '');
  const activeTab = tabs.find((t) => t.id === activeTabId) ?? tabs[0];

  const [dirItems, setDirItems] = useState<DirItem[]>([]);
  const [dirError, setDirError] = useState('');
  const [searchHits, setSearchHits] = useState<SearchHit[]>([]);
  const [searchMeta, setSearchMeta] = useState<{ total: number; ms: number; error: string }>({
    total: 0,
    ms: 0,
    error: '',
  });
  const [searchDraft, setSearchDraft] = useState('');

  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [sortKey, setSortKey] = useState<SortKey>('name');
  const [sortAsc, setSortAsc] = useState(true);

  const [editingAddr, setEditingAddr] = useState(false);
  const [addrDraft, setAddrDraft] = useState('');

  const [clipboard, setClipboard] = useState<{ paths: string[]; cut: boolean } | null>(null);
  const [txEngine, setTxEngine] = useState<'win32' | 'robocopy'>('win32');
  const [transfers, setTransfers] = useState<TransferEvent[]>([]);
  const [indexingMsg, setIndexingMsg] = useState('');

  const [modal, setModal] = useState<
    | null
    | { kind: 'newfolder' }
    | { kind: 'rename'; path: string; current: string }
    | { kind: 'delete'; paths: string[] }
  >(null);
  const [modalInput, setModalInput] = useState('');

  const searchInputRef = useRef<HTMLInputElement>(null);

  const refreshDrives = useCallback(async () => {
    try {
      setDrives(await api.listDrives());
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
      await refreshDrives();
      try {
        setBloat(await api.scanQuickBloat());
      } catch {
        /* ignore */
      }
    })();
  }, [refreshDrives]);

  useEffect(() => {
    document.documentElement.setAttribute('data-theme', theme);
  }, [theme]);

  useEffect(() => {
    const offs = [
      onEvent<TransferEvent>('transfer:progress', (ev) => {
        setTransfers((prev) => {
          const idx = prev.findIndex((p) => p.id === ev.id);
          if (idx === -1) return [ev, ...prev].slice(0, 8);
          const next = [...prev];
          next[idx] = ev;
          return next;
        });
      }),
      onEvent<TransferEvent>('transfer:done', (ev) => {
        setTransfers((prev) => {
          const idx = prev.findIndex((p) => p.id === ev.id);
          if (idx === -1) return [ev, ...prev].slice(0, 8);
          const next = [...prev];
          next[idx] = ev;
          return next;
        });
        if (activeTab.view === 'folder') {
          void loadFolder(activeTab.path);
        }
      }),
      onEvent<{ root: string; files: number }>('index:progress', (ev) => {
        setIndexingMsg(`Indexing ${ev.root} (${ev.files.toLocaleString()} files)...`);
      }),
      onEvent<{ root: string; files?: number; error?: string }>('index:done', (ev) => {
        setIndexingMsg(ev.error ? `Index failed: ${ev.error}` : '');
        void refreshDrives();
      }),
    ];
    return () => offs.forEach((off) => off());
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [activeTab.view, activeTab.path, refreshDrives]);

  const loadFolder = useCallback(async (path: string) => {
    setDirError('');
    try {
      const items = await api.listDir(path);
      setDirItems(items);
    } catch (e) {
      setDirItems([]);
      setDirError(String(e));
    }
  }, []);

  useEffect(() => {
    setSelected(new Set());
    if (activeTab.view === 'folder') {
      void loadFolder(activeTab.path);
      setSearchDraft('');
    } else if (activeTab.view === 'search') {
      setSearchDraft(activeTab.searchQuery);
    }
  }, [activeTab.id, activeTab.view, activeTab.path, activeTab.searchQuery, loadFolder]);

  const navigate = useCallback(
    (view: ViewKind, path = '', searchQuery = '', searchRoot = '') => {
      setTabs((prev) =>
        prev.map((t) => {
          if (t.id !== activeTab.id) return t;
          const entry = { view, path, searchQuery, searchRoot };
          const nextHist = [...t.history.slice(0, t.historyIdx + 1), entry];
          return {
            ...t,
            view,
            path,
            searchQuery,
            searchRoot: searchRoot || (path ? driveRootOf(path) : t.searchRoot),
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
          historyIdx: ni,
        };
      })
    );
  };

  const goUp = () => {
    if (activeTab.view !== 'folder') return;
    const p = parentDirOf(activeTab.path);
    if (!p) navigate('thispc');
    else navigate('folder', p);
  };

  const runSearch = async (query: string) => {
    const q = query.trim();
    const root = activeTab.view === 'folder' ? driveRootOf(activeTab.path) : activeTab.searchRoot || 'C:\\';
    if (!q) return;
    navigate('search', root, q, root);
    setSearchMeta({ total: 0, ms: 0, error: '' });
    try {
      const res = await api.searchDrive(q, root, '', '', 300);
      setSearchHits(res.hits);
      setSearchMeta({ total: res.total_matches, ms: res.search_ms, error: '' });
    } catch (e) {
      setSearchHits([]);
      setSearchMeta({ total: 0, ms: 0, error: String(e) });
    }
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

  const handlePaste = async () => {
    if (!clipboard || activeTab.view !== 'folder') return;
    try {
      await api.startTransfer({
        sources: clipboard.paths,
        dest_dir: activeTab.path,
        move: clipboard.cut,
        engine: txEngine,
        conflict: 'skip',
        workers: 16,
        verify: false,
      });
      if (clipboard.cut) setClipboard(null);
    } catch (e) {
      setDirError(String(e));
    }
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
        await api.deleteItems(current.paths, false);
        setSelected(new Set());
        if (activeTab.view === 'folder') await loadFolder(activeTab.path);
      }
    } catch (e) {
      setDirError(String(e));
    }
  };

  // Global keyboard shortcuts matching Windows 11 File Explorer muscle memory.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null;
      const typing = target?.tagName === 'INPUT' || target?.tagName === 'TEXTAREA' || target?.tagName === 'SELECT';
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        searchInputRef.current?.focus();
        searchInputRef.current?.select();
      } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 't') {
        e.preventDefault();
        addTab();
      } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'w') {
        e.preventDefault();
        closeTab(activeTab.id);
      } else if (!typing && e.key === 'F2' && selected.size === 1) {
        const p = Array.from(selected)[0];
        setModalInput(baseNameOf(p));
        setModal({ kind: 'rename', path: p, current: baseNameOf(p) });
      } else if (!typing && e.key === 'Delete' && selected.size > 0) {
        setModal({ kind: 'delete', paths: Array.from(selected) });
      } else if (!typing && (e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'c' && selected.size > 0) {
        setClipboard({ paths: Array.from(selected), cut: false });
      } else if (!typing && (e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'x' && selected.size > 0) {
        setClipboard({ paths: Array.from(selected), cut: true });
      } else if (!typing && (e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'v' && clipboard) {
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

  const searchScope = activeTab.view === 'folder' ? driveRootOf(activeTab.path) : activeTab.searchRoot || 'C:\\';
  const crumbs = activeTab.view === 'folder' ? splitBreadcrumbs(activeTab.path) : [];
  const selectedSize = dirItems
    .filter((i) => selected.has(i.path) && !i.is_dir)
    .reduce((acc, i) => acc + i.size_bytes, 0);

  return (
    <div className="shell">
      {/* Tabbed Windows 11 Title Bar */}
      <header className="tabbar">
        <div className="tabs-scroll">
          {tabs.map((t) => (
            <div
              key={t.id}
              className={`tab${t.id === activeTab.id ? ' active' : ''}`}
              onClick={() => setActiveTabId(t.id)}
            >
              {t.view === 'thispc' ? <ComputerIcon size={14} /> : t.view === 'folder' ? <FolderIcon size={14} /> : <NavIcon kind={t.view} size={14} />}
              <span className="tab-title">{tabTitle(t, drives)}</span>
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
          disabled={selected.size === 0}
          onClick={() => setClipboard({ paths: Array.from(selected), cut: true })}
        >
          <CutIcon />
        </button>
        <button
          className="cmd-btn"
          title="Copy (Ctrl+C)"
          disabled={selected.size === 0}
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
          disabled={selected.size !== 1}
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
          disabled={selected.size === 0}
          onClick={() => setModal({ kind: 'delete', paths: Array.from(selected) })}
        >
          <TrashIcon />
        </button>
        <div className="cmd-spacer" />
        <span className="muted" style={{ fontSize: 11.5, marginRight: 4 }}>Copy engine:</span>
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
        <button className="nav-icon-btn" aria-label="Up" disabled={activeTab.view !== 'folder'} onClick={goUp}>
          <UpIcon />
        </button>
        <button
          className="nav-icon-btn"
          aria-label="Refresh"
          onClick={() => {
            if (activeTab.view === 'folder') void loadFolder(activeTab.path);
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
                <span>{activeTab.view === 'thispc' ? 'This PC' : tabTitle(activeTab, drives)}</span>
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
            placeholder={`Search ${searchScope}`}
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
                  className={`nav-item${activeTab.view === 'folder' && activeTab.path.toLowerCase() === q.path.toLowerCase() ? ' active' : ''}`}
                  onClick={() => navigate('folder', q.path)}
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
              className={`nav-item${activeTab.view === 'folder' && activeTab.path.toLowerCase() === d.root.toLowerCase() ? ' active' : ''}`}
              onClick={() => navigate('folder', d.root)}
            >
              <DriveMiniIcon size={15} />
              <span className="nav-label">{d.label} ({d.letter}:)</span>
            </button>
          ))}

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
                <span className="count">({drives.length})</span>
              </div>
              <div className="drives-grid">
                {drives.map((d) => {
                  const crit = d.used_pct >= 88;
                  return (
                    <div
                      key={d.root}
                      className="drive-card"
                      onDoubleClick={() => navigate('folder', d.root)}
                      onClick={(e) => {
                        if ((e.target as HTMLElement).tagName !== 'BUTTON') {
                          navigate('folder', d.root);
                        }
                      }}
                    >
                      <DriveIcon critical={crit} />
                      <div className="drive-meta">
                        <div className="drive-title">{d.label} ({d.letter}:)</div>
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
                              ? `${formatRelativeTime(d.index_built_at)} · ${d.index_files.toLocaleString()} files`
                              : 'Not indexed for instant search'}
                          </span>
                          <button
                            className="inline-link"
                            onClick={(e) => {
                              e.stopPropagation();
                              void api.buildIndex(d.root);
                            }}
                          >
                            {d.indexed ? 'Refresh' : 'Index'}
                          </button>
                        </div>
                      </div>
                    </div>
                  );
                })}
              </div>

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
              <div className="empty-state">
                <h3>Cannot open folder</h3>
                <p>{dirError}</p>
              </div>
            ) : (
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
              />
            ))}

          {activeTab.view === 'search' && (
            searchMeta.error ? (
              <div className="empty-state">
                <h3>Index needed for instant search</h3>
                <p>{searchMeta.error}</p>
                <button
                  className="cmd-btn primary"
                  onClick={() => void api.buildIndex(activeTab.searchRoot)}
                >
                  Build index for {activeTab.searchRoot}
                </button>
              </div>
            ) : (
              <>
                <div style={{ padding: '8px 16px', fontSize: 12, color: 'var(--text-secondary)', borderBottom: '1px solid var(--border-subtle)' }}>
                  {searchMeta.total.toLocaleString()} matches for <strong>{activeTab.searchQuery}</strong> under {activeTab.searchRoot} ({searchMeta.ms.toFixed(1)} ms)
                </div>
                <SearchTable
                  hits={searchHits}
                  selected={selected}
                  onSelect={handleSelect}
                  onOpenHit={(hit) => {
                    if (hit.is_dir) navigate('folder', hit.path);
                    else void api.openPath(hit.path);
                  }}
                />
              </>
            )
          )}

          {activeTab.view === 'cleanup' && (
            <CleanUpView onDone={() => void api.scanQuickBloat().then(setBloat).catch(() => {})} />
          )}
          {activeTab.view === 'apps' && (
            <AppsView drives={drives} onOpenPath={(p) => navigate('folder', p)} />
          )}
          {activeTab.view === 'projects' && (
            <ProjectsView
              drives={drives}
              onOpenPath={(p) => navigate('folder', p)}
              onDelete={(p) => setModal({ kind: 'delete', paths: [p] })}
            />
          )}
          {activeTab.view === 'dupes' && (
            <DupesView drives={drives} onReveal={(p) => void api.revealInExplorer(p)} />
          )}
          {activeTab.view === 'categories' && <CategoriesView drives={drives} />}
          {activeTab.view === 'tidy' && (
            <TidyView drives={drives} onReveal={(p) => void api.revealInExplorer(p)} />
          )}
        </main>
      </div>

      {/* Collapsible Transfer Drawer */}
      {transfers.length > 0 && (
        <div className="transfer-drawer">
          {transfers.map((tx) => {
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
                <span style={{ color: 'var(--text-secondary)' }}>
                  {tx.done
                    ? tx.error ?? `${formatBytes(tx.bytes_done)} · ${formatBytes(tx.bytes_per_sec)}/s`
                    : `${formatBytes(tx.bytes_per_sec)}/s · ${formatETA(tx.eta_sec)}`}
                </span>
                {tx.done ? (
                  <button
                    className="inline-link"
                    onClick={() => setTransfers((prev) => prev.filter((p) => p.id !== tx.id))}
                  >
                    Dismiss
                  </button>
                ) : (
                  <button className="inline-link" style={{ color: 'var(--danger)' }} onClick={() => void api.cancelTransfer(tx.id)}>
                    Cancel
                  </button>
                )}
              </div>
            );
          })}
        </div>
      )}

      {/* Status Bar */}
      <footer className="statusbar">
        <div className="status-left">
          {activeTab.view === 'folder' && (
            <>
              <span>{dirItems.length.toLocaleString()} items</span>
              {selected.size > 0 && (
                <span>
                  {selected.size} selected{selectedSize > 0 ? ` (${formatBytes(selectedSize)})` : ''}
                </span>
              )}
            </>
          )}
          {activeTab.view === 'thispc' && <span>{drives.length} drives</span>}
          {clipboard && <span>Clipboard: {clipboard.paths.length} ({clipboard.cut ? 'cut' : 'copy'})</span>}
          {indexingMsg && <span style={{ color: 'var(--accent)' }}>{indexingMsg}</span>}
        </div>
        <div className="status-right">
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
