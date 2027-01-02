import React, { useEffect, useMemo, useRef, useState } from 'react';
import { api } from '../api';
import { fileTypeLabel, formatBytes } from '../format';
import { FileGlyph, FolderIcon } from '../icons';
import type { DirItem, ViewMode } from '../types';
import type { SortKey } from './VirtualList';

const IMAGE_EXTS = new Set([
  '.jpg', '.jpeg', '.png', '.webp', '.gif', '.bmp', '.ico', '.tif', '.tiff', '.heic', '.avif',
]);
const VIDEO_EXTS = new Set([
  '.mp4', '.mkv', '.mov', '.avi', '.webm', '.wmv', '.m4v', '.mpeg', '.mpg',
]);
const PDF_EXTS = new Set(['.pdf']);

export function supportsThumbnail(item: { is_dir: boolean; ext: string }): boolean {
  if (item.is_dir) return false;
  const e = item.ext.toLowerCase();
  return IMAGE_EXTS.has(e) || VIDEO_EXTS.has(e) || PDF_EXTS.has(e);
}

export function isVideoExt(ext: string): boolean {
  return VIDEO_EXTS.has(ext.toLowerCase());
}

export function isAdminProtectedFolder(path: string, isDir: boolean): boolean {
  if (!isDir) return false;
  const p = path.toLowerCase().replace(/\\+$/, '');
  return (
    p.endsWith('\\windows\\system32') ||
    p.endsWith('\\windows\\syswow64') ||
    p.endsWith('\\windows\\winsxs') ||
    p.endsWith('\\windows\\boot') ||
    p.endsWith('\\windows\\servicing') ||
    p.endsWith('\\windows\\systemapps') ||
    p.endsWith('\\windows\\installer') ||
    p.endsWith('\\windows\\security') ||
    p.endsWith(':\\system volume information') ||
    p.endsWith(':\\recovery') ||
    p.endsWith(':\\$recycle.bin')
  );
}

// Client-side thumbnail cache (keyed by path + mod_time_ms) to avoid redundant IPC calls.
const thumbMemo = new Map<string, string | null>();
const MAX_MEMO = 400;

export function useItemThumbnail(item: DirItem | null, enabled: boolean, size = 256): string | null {
  const key = item ? `${item.path}|${item.mod_time_ms}|${size}` : '';
  const [uri, setUri] = useState<string | null>(() => (key && thumbMemo.has(key) ? thumbMemo.get(key)! : null));

  useEffect(() => {
    if (!item || !enabled || !supportsThumbnail(item)) {
      setUri(null);
      return;
    }
    if (thumbMemo.has(key)) {
      setUri(thumbMemo.get(key)!);
      return;
    }
    let cancelled = false;
    void api
      .getThumbnail(item.path, size)
      .then((res) => {
        if (cancelled) return;
        const val = res || null;
        if (val !== null) {
          if (thumbMemo.size >= MAX_MEMO) {
            const first = thumbMemo.keys().next().value;
            if (first) thumbMemo.delete(first);
          }
          thumbMemo.set(key, val);
        }
        setUri(val);
      })
      .catch(() => {
        if (!cancelled) setUri(null);
      });
    return () => {
      cancelled = true;
    };
  }, [item, enabled, key, size]);

  return uri;
}

const ShieldBadge: React.FC = () => (
  <span className="lock-badge" title="Administrator permission required">
    <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.1">
      <path d="M12 3L4 6.5v5.2c0 4.8 3.4 9.1 8 10.3 4.6-1.2 8-5.5 8-10.3V6.5L12 3Z" />
      <path d="M12 8v4M12 15.5h.01" strokeLinecap="round" />
    </svg>
  </span>
);

const ThumbVisual: React.FC<{
  item: DirItem;
  boxSize: number;
  elevated: boolean;
  readOnly?: boolean;
}> = ({ item, boxSize, elevated, readOnly }) => {
  // Rows are already viewport-virtualized, so rendered items are visible (or 1-2 rows overscan).
  const wantsThumb = !readOnly && supportsThumbnail(item) && boxSize >= 40;
  const thumb = useItemThumbnail(item, wantsThumb, boxSize >= 96 ? 256 : 160);
  const showShield = !elevated && isAdminProtectedFolder(item.path, item.is_dir);
  const iconSize = Math.max(24, Math.round(boxSize * 0.56));

  return (
    <div
      className={`thumb-frame${item.is_dir ? ' folder-frame' : ''}${thumb ? ' has-thumb' : ''}`}
      style={{ width: boxSize, height: boxSize }}
    >
      {thumb ? (
        <>
          <img className="thumb-img" src={thumb} alt={item.name} loading="lazy" draggable={false} />
          {isVideoExt(item.ext) && (
            <span className="video-badge" aria-hidden="true">
              <svg width="12" height="12" viewBox="0 0 24 24" fill="currentColor">
                <path d="M8 5v14l11-7z" />
              </svg>
            </span>
          )}
        </>
      ) : item.is_dir ? (
        <FolderIcon size={Math.round(iconSize * 1.15)} />
      ) : (
        <FileGlyph ext={item.ext} size={iconSize} />
      )}
      {showShield && <ShieldBadge />}
    </div>
  );
};

interface FileGridViewProps {
  items: DirItem[];
  viewMode: ViewMode;
  zoomPx: number;
  elevated: boolean;
  selected: Set<string>;
  sortKey: SortKey;
  sortAsc: boolean;
  onSelect: (path: string, multi: boolean) => void;
  onOpen: (item: DirItem) => void;
  onItemContextMenu?: (e: React.MouseEvent, item: DirItem) => void;
  onBgContextMenu?: (e: React.MouseEvent) => void;
  onDropOnFolder?: (destFolder: string, sources: string[], move: boolean) => void;
  onZoomDelta?: (delta: number) => void;
  readOnly?: boolean;
}

const CANVAS_PAD_X = 20;
const CANVAS_PAD_Y = 16;

export const FileGridView: React.FC<FileGridViewProps> = ({
  items,
  viewMode,
  zoomPx,
  elevated,
  selected,
  sortKey,
  sortAsc,
  onSelect,
  onOpen,
  onItemContextMenu,
  onBgContextMenu,
  onDropOnFolder,
  onZoomDelta,
  readOnly,
}) => {
  const scrollRef = useRef<HTMLDivElement>(null);
  const [dropTarget, setDropTarget] = useState('');
  const [scrollTop, setScrollTop] = useState(0);
  const [vpWidth, setVpWidth] = useState(900);
  const [vpHeight, setVpHeight] = useState(560);

  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    const update = () => {
      setVpWidth(el.clientWidth || 900);
      setVpHeight(el.clientHeight || 560);
    };
    update();
    if (typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(update);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  // Reset scroll when directory contents change dramatically.
  useEffect(() => {
    if (scrollRef.current && scrollRef.current.scrollTop > 0 && items.length === 0) {
      scrollRef.current.scrollTop = 0;
      setScrollTop(0);
    }
  }, [items.length]);

  const sorted = useMemo(() => {
    const copy = [...items];
    copy.sort((a, b) => {
      if (a.is_dir !== b.is_dir) return a.is_dir ? -1 : 1;
      let cmp = 0;
      switch (sortKey) {
        case 'date':
          cmp = a.mod_time_ms - b.mod_time_ms;
          break;
        case 'type':
          cmp = fileTypeLabel(a.is_dir, a.ext).localeCompare(fileTypeLabel(b.is_dir, b.ext));
          break;
        case 'size':
          cmp = a.size_bytes - b.size_bytes;
          break;
        default:
          cmp = a.name.localeCompare(b.name, undefined, { sensitivity: 'base' });
      }
      return sortAsc ? cmp : -cmp;
    });
    return copy;
  }, [items, sortKey, sortAsc]);

  // Compute virtual grid layout geometry for O(viewport) rendering at any folder size.
  const layout = useMemo(() => {
    const innerW = Math.max(200, vpWidth - CANVAS_PAD_X * 2);
    if (viewMode === 'list') {
      const gapX = 12;
      const gapY = 2;
      const minW = 220;
      const cols = Math.max(1, Math.floor((innerW + gapX) / (minW + gapX)));
      const rowH = 36;
      return { cols, rowH, gapX, gapY };
    }
    if (viewMode === 'tiles') {
      const gapX = 8;
      const gapY = 8;
      const minW = 250;
      const cols = Math.max(1, Math.floor((innerW + gapX) / (minW + gapX)));
      const rowH = 76;
      return { cols, rowH, gapX, gapY };
    }
    const gapX = 10;
    const gapY = 10;
    const minW = zoomPx + 38;
    const cols = Math.max(1, Math.floor((innerW + gapX) / (minW + gapX)));
    const showSub = zoomPx >= 76;
    const rowH = zoomPx + 20 + 8 + 34 + (showSub ? 18 : 0) + gapY;
    return { cols, rowH, gapX, gapY };
  }, [vpWidth, viewMode, zoomPx]);

  const totalRows = Math.ceil(sorted.length / layout.cols);
  const totalHeight = totalRows * layout.rowH;
  const overscanRows = 2;
  const startRow = Math.max(0, Math.floor((scrollTop - CANVAS_PAD_Y) / layout.rowH) - overscanRows);
  const endRow = Math.min(totalRows, Math.ceil((scrollTop + vpHeight) / layout.rowH) + overscanRows);
  const startIdx = startRow * layout.cols;
  const endIdx = Math.min(sorted.length, endRow * layout.cols);
  const visibleItems = sorted.slice(startIdx, endIdx);

  const itemDndProps = (item: DirItem) => ({
    draggable: !readOnly,
    'data-drop-path': item.is_dir ? item.path : undefined,
    onDragStart: (e: React.DragEvent) => {
      if (readOnly) return;
      const payload = selected.has(item.path) ? Array.from(selected) : [item.path];
      e.dataTransfer.setData('application/x-cleanwin-paths', JSON.stringify(payload));
      e.dataTransfer.effectAllowed = 'copyMove';
    },
    onDragOver: (e: React.DragEvent) => {
      if (readOnly || !item.is_dir || !onDropOnFolder) return;
      if (e.dataTransfer.types.includes('application/x-cleanwin-paths')) {
        e.preventDefault();
        e.dataTransfer.dropEffect = e.shiftKey ? 'move' : 'copy';
        if (dropTarget !== item.path) setDropTarget(item.path);
      }
    },
    onDragLeave: () => {
      if (dropTarget === item.path) setDropTarget('');
    },
    onDrop: (e: React.DragEvent) => {
      setDropTarget('');
      if (readOnly || !item.is_dir || !onDropOnFolder) return;
      const raw = e.dataTransfer.getData('application/x-cleanwin-paths');
      if (!raw) return;
      e.preventDefault();
      try {
        onDropOnFolder(item.path, JSON.parse(raw) as string[], e.shiftKey);
      } catch {
        /* ignore */
      }
    },
  });

  const renderItem = (item: DirItem) => {
    const isSel = selected.has(item.path);
    const isDrop = dropTarget === item.path;
    const commonProps = {
      key: item.path,
      'data-file-item': '1',
      onClick: (e: React.MouseEvent) => onSelect(item.path, e.ctrlKey || e.metaKey),
      onDoubleClick: () => onOpen(item),
      onContextMenu: (e: React.MouseEvent) => {
        if (onItemContextMenu) {
          e.preventDefault();
          e.stopPropagation();
          if (!selected.has(item.path)) onSelect(item.path, false);
          onItemContextMenu(e, item);
        }
      },
      ...itemDndProps(item),
    };

    if (viewMode === 'list') {
      return (
        <div
          {...commonProps}
          className={`list-row${isSel ? ' selected' : ''}${item.hidden ? ' hidden-item' : ''}${isDrop ? ' drop-target' : ''}`}
        >
          {item.is_dir ? <FolderIcon size={18} /> : <FileGlyph ext={item.ext} size={18} />}
          <span className="list-row-name" title={item.name}>{item.name}</span>
        </div>
      );
    }

    if (viewMode === 'tiles') {
      return (
        <div
          {...commonProps}
          className={`tile-row${isSel ? ' selected' : ''}${item.hidden ? ' hidden-item' : ''}${isDrop ? ' drop-target' : ''}`}
        >
          <ThumbVisual item={item} boxSize={48} elevated={elevated} readOnly={readOnly} />
          <div className="tile-meta">
            <div className="tile-name" title={item.name}>{item.name}</div>
            <div className="tile-sub">
              {item.is_dir ? 'Folder' : `${fileTypeLabel(false, item.ext)} · ${item.cloud ? 'Cloud' : formatBytes(item.size_bytes)}`}
            </div>
          </div>
        </div>
      );
    }

    return (
      <div
        {...commonProps}
        className={`grid-item${isSel ? ' selected' : ''}${item.hidden ? ' hidden-item' : ''}${isDrop ? ' drop-target' : ''}`}
      >
        <ThumbVisual item={item} boxSize={zoomPx} elevated={elevated} readOnly={readOnly} />
        <div className="item-name" title={item.name}>{item.name}</div>
        {zoomPx >= 76 && (
          <div className="item-sub">
            {item.is_dir
              ? !elevated && isAdminProtectedFolder(item.path, true)
                ? 'Admin required'
                : 'Folder'
              : item.cloud
              ? 'Cloud'
              : formatBytes(item.size_bytes)}
          </div>
        )}
      </div>
    );
  };

  return (
    <div
      ref={scrollRef}
      className="file-canvas"
      style={{ ['--zoom-px' as string]: `${zoomPx}px` }}
      onScroll={(e) => {
        setScrollTop(e.currentTarget.scrollTop);
      }}
      onWheel={(e) => {
        if (e.ctrlKey && onZoomDelta) {
          e.preventDefault();
          onZoomDelta(e.deltaY < 0 ? 10 : -10);
        }
      }}
      onContextMenu={(e) => {
        if ((e.target as HTMLElement).closest('[data-file-item]')) return;
        if (onBgContextMenu) {
          e.preventDefault();
          onBgContextMenu(e);
        }
      }}
    >
      {sorted.length === 0 ? (
        <div className="empty-state">
          <p>This folder is empty.</p>
        </div>
      ) : (
        <div style={{ position: 'relative', height: totalHeight, width: '100%' }}>
          <div
            style={{
              position: 'absolute',
              top: startRow * layout.rowH,
              left: 0,
              right: 0,
              display: 'grid',
              gridTemplateColumns: `repeat(${layout.cols}, minmax(0, 1fr))`,
              columnGap: layout.gapX,
              rowGap: layout.gapY,
              alignItems: 'start',
            }}
          >
            {visibleItems.map(renderItem)}
          </div>
        </div>
      )}
    </div>
  );
};
