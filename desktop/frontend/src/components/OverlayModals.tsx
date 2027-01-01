import React, { useEffect, useState } from 'react';
import { api } from '../api';
import { formatBytes, formatDate } from '../format';
import { FileGlyph, FolderIcon } from '../icons';
import type { ItemProperties } from '../types';

export const EDITABLE_EXTS = new Set([
  '.txt', '.md', '.json', '.jsonc', '.go', '.ts', '.tsx', '.js', '.jsx', '.mjs', '.cjs',
  '.py', '.rs', '.java', '.c', '.cpp', '.h', '.cs', '.css', '.scss', '.html', '.htm',
  '.xml', '.yaml', '.yml', '.toml', '.ini', '.cfg', '.conf', '.env', '.sh', '.ps1',
  '.bat', '.cmd', '.sql', '.csv', '.log', '.gitignore', '.gitattributes', '.svg',
]);

export function isEditableFile(name: string): boolean {
  const lower = name.toLowerCase();
  const dot = lower.lastIndexOf('.');
  if (dot < 0) return ['readme', 'license', 'makefile', 'dockerfile', 'env'].includes(lower);
  return EDITABLE_EXTS.has(lower.slice(dot));
}

export const EditorModal: React.FC<{ path: string; onClose: () => void; onSaved: () => void }> = ({
  path,
  onClose,
  onSaved,
}) => {
  const [content, setContent] = useState('');
  const [orig, setOrig] = useState('');
  const [name, setName] = useState('');
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [err, setErr] = useState('');
  const [status, setStatus] = useState('');

  const dirty = content !== orig;

  useEffect(() => {
    void (async () => {
      try {
        const res = await api.readTextFile(path);
        setName(res.name);
        setContent(res.content);
        setOrig(res.content);
      } catch (e) {
        setErr(String(e));
      } finally {
        setLoading(false);
      }
    })();
  }, [path]);

  const save = async () => {
    setSaving(true);
    setErr('');
    try {
      await api.writeTextFile(path, content);
      setOrig(content);
      setStatus('Saved');
      onSaved();
      setTimeout(() => setStatus(''), 1800);
    } catch (e) {
      setErr(String(e));
    } finally {
      setSaving(false);
    }
  };

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
        e.preventDefault();
        if (!loading && !err) void save();
      } else if (e.key === 'Escape') {
        if (!dirty || window.confirm('Discard unsaved changes?')) onClose();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });

  return (
    <div className="modal-backdrop">
      <div className="editor-modal">
        <div className="editor-head">
          <div style={{ minWidth: 0 }}>
            <div className="editor-title">{name || path}{dirty ? ' *' : ''}</div>
            <div className="editor-path">{path}</div>
          </div>
          <div className="tool-actions">
            {status && <span style={{ fontSize: 12, color: 'var(--tier-safe)' }}>{status}</span>}
            <button className="cmd-btn" onClick={() => void api.openWithDialog(path)}>Open with...</button>
            <button className="cmd-btn primary" disabled={!dirty || saving || Boolean(err)} onClick={() => void save()}>
              {saving ? 'Saving...' : 'Save (Ctrl+S)'}
            </button>
            <button
              className="cmd-btn"
              onClick={() => {
                if (!dirty || window.confirm('Discard unsaved changes?')) onClose();
              }}
            >
              Close
            </button>
          </div>
        </div>
        {err ? (
          <div className="empty-state">
            <h3>Cannot edit file</h3>
            <p>{err}</p>
            <button className="cmd-btn" onClick={() => void api.openWithDialog(path)}>Open with...</button>
          </div>
        ) : loading ? (
          <div className="empty-state"><p>Loading file...</p></div>
        ) : (
          <textarea
            autoFocus
            className="editor-area"
            value={content}
            spellCheck={false}
            onChange={(e) => setContent(e.target.value)}
          />
        )}
      </div>
    </div>
  );
};

export const PropertiesModal: React.FC<{ path: string; onClose: () => void }> = ({ path, onClose }) => {
  const [props, setProps] = useState<ItemProperties | null>(null);
  const [hash, setHash] = useState('');
  const [hashing, setHashing] = useState(false);
  const [err, setErr] = useState('');

  useEffect(() => {
    void (async () => {
      try {
        setProps(await api.getProperties(path));
      } catch (e) {
        setErr(String(e));
      }
    })();
  }, [path]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose]);

  const computeHash = async () => {
    setHashing(true);
    try {
      setHash(await api.computeFileHash(path));
    } catch (e) {
      setErr(String(e));
    } finally {
      setHashing(false);
    }
  };

  return (
    <div className="modal-backdrop" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="modal" style={{ width: 470 }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 10, marginBottom: 14 }}>
          {props?.is_dir ? <FolderIcon size={24} /> : <FileGlyph ext={path.slice(path.lastIndexOf('.')).toLowerCase()} size={24} />}
          <h3 style={{ margin: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
            {props?.name ?? 'Properties'}
          </h3>
        </div>
        {err && <p style={{ color: 'var(--danger)' }}>{err}</p>}
        {props && (
          <div className="prop-grid">
            <span className="prop-key">Type</span>
            <span>{props.is_dir ? 'File folder' : 'File'}</span>
            <span className="prop-key">Location</span>
            <span style={{ wordBreak: 'break-all' }}>{props.path}</span>
            <span className="prop-key">Size</span>
            <span>{formatBytes(props.size_bytes)} ({props.size_bytes.toLocaleString()} bytes)</span>
            {props.is_dir && (
              <>
                <span className="prop-key">Contains</span>
                <span>{props.file_count.toLocaleString()} files, {props.dir_count.toLocaleString()} folders</span>
              </>
            )}
            <span className="prop-key">Created</span>
            <span>{formatDate(props.created_ms)}</span>
            <span className="prop-key">Modified</span>
            <span>{formatDate(props.modified_ms)}</span>
            <span className="prop-key">Attributes</span>
            <span>{props.attrs?.length ? props.attrs.join(', ') : 'Normal'}</span>
            {!props.is_dir && (
              <>
                <span className="prop-key">SHA-256</span>
                <span style={{ wordBreak: 'break-all', fontSize: 11.5 }}>
                  {hash ? hash : (
                    <button className="inline-link" onClick={() => void computeHash()} disabled={hashing}>
                      {hashing ? 'Computing...' : 'Compute checksum'}
                    </button>
                  )}
                </span>
              </>
            )}
          </div>
        )}
        <div className="modal-actions" style={{ marginTop: 16 }}>
          <button className="cmd-btn" onClick={() => void api.openNativeProperties(path)}>
            Windows Properties...
          </button>
          <button className="cmd-btn primary" onClick={onClose}>Close</button>
        </div>
      </div>
    </div>
  );
};
