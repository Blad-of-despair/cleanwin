import React, { useEffect, useMemo, useRef, useState } from 'react';
import { DirItem, SearchHit } from '../types';
import { fileTypeLabel, formatBytes, formatDate, parentDirOf } from '../format';
import { FileGlyph, FolderIcon } from '../icons';

const ROW_HEIGHT = 30;
const OVERSCAN = 12;

export type SortKey = 'name' | 'date' | 'type' | 'size';

interface FolderTableProps {
  items: DirItem[];
  selected: Set<string>;
  sortKey: SortKey;
  sortAsc: boolean;
  onSort: (key: SortKey) => void;
  onSelect: (path: string, multi: boolean) => void;
  onOpen: (item: DirItem) => void;
  onItemContextMenu?: (e: React.MouseEvent, item: DirItem) => void;
  onBgContextMenu?: (e: React.MouseEvent) => void;
  onDropOnFolder?: (destFolder: string, sources: string[], move: boolean) => void;
  readOnly?: boolean;
}

export const FolderTable: React.FC<FolderTableProps> = ({
  items,
  selected,
  sortKey,
  sortAsc,
  onSort,
  onSelect,
  onOpen,
  onItemContextMenu,
  onBgContextMenu,
  onDropOnFolder,
  readOnly,
}) => {
  const bodyRef = useRef<HTMLDivElement>(null);
  const [scrollTop, setScrollTop] = useState(0);
  const [viewportH, setViewportH] = useState(520);

  useEffect(() => {
    const el = bodyRef.current;
    if (!el || typeof ResizeObserver === 'undefined') return;
    setViewportH(el.clientHeight || 520);
    const ro = new ResizeObserver(() => setViewportH(el.clientHeight || 520));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  const [dropTarget, setDropTarget] = useState('');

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

  const startIdx = Math.max(0, Math.floor(scrollTop / ROW_HEIGHT) - OVERSCAN);
  const endIdx = Math.min(sorted.length, Math.ceil((scrollTop + viewportH) / ROW_HEIGHT) + OVERSCAN);
  const slice = sorted.slice(startIdx, endIdx);

  const arrow = (k: SortKey) => (sortKey === k ? (sortAsc ? ' ↑' : ' ↓') : '');

  return (
    <div className="table-wrap">
      <div className="table-head cols-folder">
        <button className="col-btn" onClick={() => onSort('name')}>Name{arrow('name')}</button>
        <button className="col-btn" onClick={() => onSort('date')}>Date modified{arrow('date')}</button>
        <button className="col-btn" onClick={() => onSort('type')}>Type{arrow('type')}</button>
        <button className="col-btn right" onClick={() => onSort('size')}>Size{arrow('size')}</button>
      </div>
      <div
        ref={bodyRef}
        className="table-body"
        onContextMenu={(e) => {
          if ((e.target as HTMLElement).closest('.vrow')) return;
          if (onBgContextMenu) {
            e.preventDefault();
            onBgContextMenu(e);
          }
        }}
        onScroll={(e) => {
          const el = e.currentTarget;
          setScrollTop(el.scrollTop);
          if (el.clientHeight !== viewportH) setViewportH(el.clientHeight);
        }}
      >
        <div style={{ height: sorted.length * ROW_HEIGHT, position: 'relative' }}>
          {slice.map((item, offset) => {
            const idx = startIdx + offset;
            const isSel = selected.has(item.path);
            const isDrop = dropTarget === item.path;
            return (
              <div
                key={item.path}
                draggable={!readOnly}
                data-drop-path={item.is_dir ? item.path : undefined}
                className={`vrow cols-folder${isSel ? ' selected' : ''}${item.hidden ? ' hidden-item' : ''}${isDrop ? ' drop-target' : ''}`}
                style={{ top: idx * ROW_HEIGHT }}
                onClick={(e) => onSelect(item.path, e.ctrlKey || e.metaKey)}
                onDoubleClick={() => onOpen(item)}
                onContextMenu={(e) => {
                  if (onItemContextMenu) {
                    e.preventDefault();
                    e.stopPropagation();
                    if (!selected.has(item.path)) onSelect(item.path, false);
                    onItemContextMenu(e, item);
                  }
                }}
                onDragStart={(e) => {
                  if (readOnly) return;
                  const payload = selected.has(item.path) ? Array.from(selected) : [item.path];
                  e.dataTransfer.setData('application/x-cleanwin-paths', JSON.stringify(payload));
                  e.dataTransfer.effectAllowed = 'copyMove';
                }}
                onDragOver={(e) => {
                  if (readOnly || !item.is_dir || !onDropOnFolder) return;
                  if (e.dataTransfer.types.includes('application/x-cleanwin-paths')) {
                    e.preventDefault();
                    e.dataTransfer.dropEffect = e.shiftKey ? 'move' : 'copy';
                    if (dropTarget !== item.path) setDropTarget(item.path);
                  }
                }}
                onDragLeave={() => {
                  if (dropTarget === item.path) setDropTarget('');
                }}
                onDrop={(e) => {
                  setDropTarget('');
                  if (readOnly || !item.is_dir || !onDropOnFolder) return;
                  const raw = e.dataTransfer.getData('application/x-cleanwin-paths');
                  if (!raw) return;
                  e.preventDefault();
                  try {
                    const sources = JSON.parse(raw) as string[];
                    onDropOnFolder(item.path, sources, e.shiftKey);
                  } catch {
                    /* ignore */
                  }
                }}
              >
                <div className="cell-name">
                  {item.is_dir ? <FolderIcon size={16} /> : <FileGlyph ext={item.ext} size={16} />}
                  <span className="label" title={item.name}>{item.name}</span>
                </div>
                <div className="cell-text">{formatDate(item.mod_time_ms)}</div>
                <div className="cell-text">{fileTypeLabel(item.is_dir, item.ext)}</div>
                <div className="cell-size">{item.is_dir ? '' : item.cloud ? 'Cloud' : formatBytes(item.size_bytes)}</div>
              </div>
            );
          })}
        </div>
        {sorted.length === 0 && (
          <div className="empty-state">
            <p>This folder is empty.</p>
          </div>
        )}
      </div>
    </div>
  );
};

interface SearchTableProps {
  hits: SearchHit[];
  selected: Set<string>;
  onSelect: (path: string, multi: boolean) => void;
  onOpenHit: (hit: SearchHit) => void;
  onHitContextMenu?: (e: React.MouseEvent, hit: SearchHit) => void;
}

export const SearchTable: React.FC<SearchTableProps> = ({ hits, selected, onSelect, onOpenHit, onHitContextMenu }) => {
  const [scrollTop, setScrollTop] = useState(0);
  const [viewportH, setViewportH] = useState(520);
  const safeHits = Array.isArray(hits) ? hits : [];

  const startIdx = Math.max(0, Math.floor(scrollTop / ROW_HEIGHT) - OVERSCAN);
  const endIdx = Math.min(safeHits.length, Math.ceil((scrollTop + viewportH) / ROW_HEIGHT) + OVERSCAN);
  const slice = safeHits.slice(startIdx, endIdx);

  return (
    <div className="table-wrap">
      <div className="table-head cols-search">
        <span className="col-btn">Name</span>
        <span className="col-btn">In folder</span>
        <span className="col-btn right">Size</span>
      </div>
      <div
        className="table-body"
        onScroll={(e) => {
          const el = e.currentTarget;
          setScrollTop(el.scrollTop);
          if (el.clientHeight !== viewportH) setViewportH(el.clientHeight);
        }}
      >
        <div style={{ height: safeHits.length * ROW_HEIGHT, position: 'relative' }}>
          {slice.map((hit, offset) => {
            const idx = startIdx + offset;
            const ext = hit.is_dir ? '' : hit.name.slice(hit.name.lastIndexOf('.')).toLowerCase();
            return (
              <div
                key={hit.path}
                className={`vrow cols-search${selected.has(hit.path) ? ' selected' : ''}`}
                style={{ top: idx * ROW_HEIGHT }}
                onClick={(e) => onSelect(hit.path, e.ctrlKey || e.metaKey)}
                onDoubleClick={() => onOpenHit(hit)}
                onContextMenu={(e) => {
                  if (onHitContextMenu) {
                    e.preventDefault();
                    e.stopPropagation();
                    if (!selected.has(hit.path)) onSelect(hit.path, false);
                    onHitContextMenu(e, hit);
                  }
                }}
              >
                <div className="cell-name">
                  {hit.is_dir ? <FolderIcon size={16} /> : <FileGlyph ext={ext} size={16} />}
                  <span className="label" title={hit.name}>{hit.name}</span>
                </div>
                <div className="cell-text" title={parentDirOf(hit.path)}>{parentDirOf(hit.path)}</div>
                <div className="cell-size">{formatBytes(hit.size_bytes)}</div>
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
};
