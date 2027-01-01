import React, { useEffect, useState } from 'react';
import { api } from '../api';
import { formatBytes, formatSignedBytes } from '../format';
import type {
  AppsReport,
  CategoriesReport,
  CleanSummary,
  DriveInfo,
  DupeReport,
  Finding,
  ProjectsReport,
  QuickBloatSummary,
  TidyReport,
} from '../types';

export const CleanUpView: React.FC<{ onDone: (summary: CleanSummary) => void }> = ({ onDone }) => {
  const [data, setData] = useState<QuickBloatSummary | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [checked, setChecked] = useState<Set<string>>(new Set());
  const [recycle, setRecycle] = useState(false);
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [lastResult, setLastResult] = useState<CleanSummary | null>(null);
  const [err, setErr] = useState('');

  const scan = async () => {
    setLoading(true);
    setErr('');
    try {
      const res = await api.scanQuickBloat();
      setData(res);
      const defaults = new Set<string>();
      for (const f of res.findings) {
        if (f.rule.tier === 'safe' && f.reclaim_bytes > 0 && !f.blocked) {
          defaults.add(f.rule.id);
        }
      }
      setChecked(defaults);
    } catch (e) {
      setErr(String(e));
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void scan();
  }, []);

  const toggle = (id: string) => {
    setChecked((prev) => {
      const n = new Set(prev);
      if (n.has(id)) n.delete(id);
      else n.add(id);
      return n;
    });
  };

  const selectedBytes =
    data?.findings
      .filter((f) => checked.has(f.rule.id))
      .reduce((acc, f) => acc + f.reclaim_bytes, 0) ?? 0;

  const runClean = async () => {
    setConfirmOpen(false);
    setBusy(true);
    setErr('');
    try {
      const sum = await api.applyClean(Array.from(checked), recycle);
      setLastResult(sum);
      onDone(sum);
      await scan();
    } catch (e) {
      setErr(String(e));
    } finally {
      setBusy(false);
    }
  };

  const renderGroup = (tier: 'safe' | 'cache' | 'review', title: string, total: number) => {
    const group: Finding[] = data?.findings.filter((f) => f.rule.tier === tier) ?? [];
    if (group.length === 0) return null;
    return (
      <div className="tier-group" key={tier}>
        <div className="tier-title">
          <span>{title}</span>
          <span>{formatBytes(total)}</span>
        </div>
        <table className="list-table">
          <thead>
            <tr>
              <th style={{ width: 32 }}></th>
              <th>Rule</th>
              <th>Location</th>
              <th className="num">Size</th>
            </tr>
          </thead>
          <tbody>
            {group.map((f) => (
              <tr key={f.rule.id}>
                <td>
                  <input
                    type="checkbox"
                    checked={checked.has(f.rule.id)}
                    disabled={f.blocked || f.reclaim_bytes === 0}
                    onChange={() => toggle(f.rule.id)}
                  />
                </td>
                <td>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                    <span className={`badge ${f.rule.tier}`}>{f.rule.tier}</span>
                    <span>{f.rule.name}</span>
                  </div>
                  {f.rule.rebuild_note && (
                    <div className="muted" style={{ fontSize: 11.5, marginTop: 2 }}>{f.rule.rebuild_note}</div>
                  )}
                </td>
                <td style={{ fontSize: 12, color: 'var(--text-secondary)', wordBreak: 'break-all' }}>
                  {f.targets.map((t) => t.path).join(', ')}
                  {f.blocked_note && <div style={{ color: 'var(--tier-review)' }}>Blocked: {f.blocked_note}</div>}
                </td>
                <td className="num">
                  {formatBytes(f.reclaim_bytes)}
                  {Boolean(f.skipped_bytes) && (
                    <div className="muted" style={{ fontSize: 11 }}>
                      {formatBytes(f.skipped_bytes ?? 0)} recent
                    </div>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    );
  };

  return (
    <div className="content-scroll">
      <div className="tool-header">
        <div>
          <h2 className="tool-title">Clean Up</h2>
          <p className="tool-subtitle">
            {loading
              ? 'Scanning developer caches and temp folders...'
              : data
              ? `Scanned in ${(data.elapsed_ms / 1000).toFixed(2)}s — ${formatBytes(data.safe_bytes)} safe, ${formatBytes(data.cache_bytes)} cache, ${formatBytes(data.review_bytes)} review`
              : ''}
          </p>
        </div>
        <div className="tool-actions">
          <label style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 12, color: 'var(--text-secondary)' }}>
            <input type="checkbox" checked={recycle} onChange={(e) => setRecycle(e.target.checked)} />
            Send to Recycle Bin
          </label>
          <button className="cmd-btn" onClick={() => void scan()} disabled={loading || busy}>
            Rescan
          </button>
          <button
            className="cmd-btn primary"
            disabled={checked.size === 0 || loading || busy}
            onClick={() => setConfirmOpen(true)}
          >
            Clean selected ({formatBytes(selectedBytes)})
          </button>
        </div>
      </div>

      {err && <p style={{ color: 'var(--danger)' }}>{err}</p>}
      {lastResult && (
        <div className="health-strip" style={{ marginBottom: 14 }}>
          <span>
            Reclaimed <strong>{formatBytes(lastResult.deleted_bytes)}</strong> ({lastResult.deleted_files} files)
            {lastResult.audit_log_path && <span className="muted"> (log: {lastResult.audit_log_path})</span>}
          </span>
        </div>
      )}

      {data && !loading && (
        <>
          {renderGroup('safe', 'Tier 0 — Safe to delete', data.safe_bytes)}
          {renderGroup('cache', 'Tier 1 — Re-downloadable caches', data.cache_bytes)}
          {renderGroup('review', 'Tier 2 — Review required', data.review_bytes)}
        </>
      )}

      {confirmOpen && (
        <div className="modal-backdrop">
          <div className="modal">
            <h3>Confirm cleanup</h3>
            <p>
              Remove <strong>{formatBytes(selectedBytes)}</strong> across {checked.size} selected rule(s)
              {recycle ? ' by moving to the Recycle Bin' : ' permanently'}? Locked files and files protected by
              age guards are skipped automatically.
            </p>
            <div className="modal-actions">
              <button className="cmd-btn" onClick={() => setConfirmOpen(false)}>Cancel</button>
              <button className="cmd-btn primary" onClick={() => void runClean()}>Clean now</button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};

export const AppsView: React.FC<{ drives: DriveInfo[]; onOpenPath: (p: string) => void }> = ({ drives, onOpenPath }) => {
  const [root, setRoot] = useState(drives[0]?.root ?? 'C:\\');
  const [msix, setMsix] = useState(false);
  const [data, setData] = useState<AppsReport | null>(null);
  const [loading, setLoading] = useState(false);
  const [filter, setFilter] = useState('');
  const [err, setErr] = useState('');

  const load = async (r = root, inc = msix) => {
    setLoading(true);
    setErr('');
    try {
      setData(await api.getApps(r, inc));
    } catch (e) {
      setErr(String(e));
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const rows = (data?.apps ?? []).filter((a) =>
    !filter.trim() || a.name.toLowerCase().includes(filter.trim().toLowerCase())
  );

  return (
    <div className="content-scroll">
      <div className="tool-header">
        <div>
          <h2 className="tool-title">Installed Apps</h2>
          <p className="tool-subtitle">
            {loading
              ? 'Correlating Windows Registry with on-disk footprint...'
              : data
              ? `${data.app_count} apps — ${formatBytes(data.total_reported_bytes)} reported by Windows, ${formatBytes(data.total_actual_bytes)} actual (${data.missing_reported_count} had no size)`
              : ''}
          </p>
        </div>
        <div className="tool-actions">
          <input
            className="cmd-select"
            style={{ width: 160, cursor: 'text' }}
            placeholder="Filter apps..."
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
          />
          <select className="cmd-select" value={root} onChange={(e) => { setRoot(e.target.value); void load(e.target.value, msix); }}>
            {drives.map((d) => <option key={d.root} value={d.root}>{d.root}</option>)}
          </select>
          <label style={{ display: 'inline-flex', alignItems: 'center', gap: 5, fontSize: 12, color: 'var(--text-secondary)' }}>
            <input type="checkbox" checked={msix} onChange={(e) => { setMsix(e.target.checked); void load(root, e.target.checked); }} />
            Include Store/MSIX
          </label>
          <button className="cmd-btn" onClick={() => void load()} disabled={loading}>Refresh</button>
        </div>
      </div>
      {err && <p style={{ color: 'var(--danger)' }}>{err}</p>}
      <table className="list-table">
        <thead>
          <tr>
            <th>Application</th>
            <th className="num">Reported</th>
            <th className="num">Actual</th>
            <th className="num">Diff</th>
            <th>Breakdown</th>
          </tr>
        </thead>
        <tbody>
          {rows.slice(0, 120).map((a) => (
            <tr key={`${a.name}-${a.version ?? ''}`}>
              <td>
                <div>{a.name}</div>
                {a.publisher && <div className="muted" style={{ fontSize: 11.5 }}>{a.publisher}</div>}
              </td>
              <td className="num">{a.reported_bytes ? formatBytes(a.reported_bytes) : <span className="muted">(none)</span>}</td>
              <td className="num"><strong>{formatBytes(a.actual_bytes)}</strong></td>
              <td className={`num ${a.diff_bytes > 0 ? 'diff-pos' : a.diff_bytes < 0 ? 'diff-neg' : ''}`}>
                {formatSignedBytes(a.diff_bytes)}
              </td>
              <td style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
                {a.program_bytes > 0 && `prog ${formatBytes(a.program_bytes)}`}
                {a.program_bytes > 0 && a.data_bytes > 0 && ' + '}
                {a.data_bytes > 0 && `data ${formatBytes(a.data_bytes)}`}
                {a.program_path && (
                  <>
                    {' '}
                    <button className="inline-link" onClick={() => onOpenPath(a.program_path!)}>Open</button>
                  </>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
};

export const ProjectsView: React.FC<{ drives: DriveInfo[]; onOpenPath: (p: string) => void; onDelete: (p: string) => void }> = ({
  drives,
  onOpenPath,
  onDelete,
}) => {
  const [root, setRoot] = useState(drives.find((d) => d.letter === 'D')?.root ?? drives[0]?.root ?? 'C:\\');
  const [olderThan, setOlderThan] = useState(14);
  const [data, setData] = useState<ProjectsReport | null>(null);
  const [loading, setLoading] = useState(false);

  const load = async (r = root, days = olderThan) => {
    setLoading(true);
    try {
      setData(await api.getProjects(r, days));
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  return (
    <div className="content-scroll">
      <div className="tool-header">
        <div>
          <h2 className="tool-title">Project Bloat</h2>
          <p className="tool-subtitle">
            {loading
              ? 'Scanning project artifacts...'
              : data
              ? `${formatBytes(data.total_bytes)} total, ${formatBytes(data.stale_bytes)} stale (≥ ${data.older_than_days}d)`
              : ''}
          </p>
        </div>
        <div className="tool-actions">
          <select className="cmd-select" value={root} onChange={(e) => { setRoot(e.target.value); void load(e.target.value, olderThan); }}>
            {drives.map((d) => <option key={d.root} value={d.root}>{d.root}</option>)}
          </select>
          <select className="cmd-select" value={olderThan} onChange={(e) => { const d = Number(e.target.value); setOlderThan(d); void load(root, d); }}>
            <option value={7}>Stale ≥ 7d</option>
            <option value={14}>Stale ≥ 14d</option>
            <option value={30}>Stale ≥ 30d</option>
            <option value={90}>Stale ≥ 90d</option>
          </select>
          <button className="cmd-btn" onClick={() => void load()} disabled={loading}>Refresh</button>
        </div>
      </div>
      <table className="list-table">
        <thead>
          <tr>
            <th>Kind</th>
            <th className="num">Size</th>
            <th className="num">Age</th>
            <th>State</th>
            <th>Path</th>
            <th></th>
          </tr>
        </thead>
        <tbody>
          {(data?.artifacts ?? []).slice(0, 120).map((a) => (
            <tr key={a.path}>
              <td>{a.kind}</td>
              <td className="num">{formatBytes(a.size_bytes)}</td>
              <td className="num">{a.age_days}d</td>
              <td>{a.stale ? <span className="badge stale">stale</span> : <span className="muted">active</span>}</td>
              <td style={{ fontSize: 12, color: 'var(--text-secondary)', wordBreak: 'break-all' }}>{a.path}</td>
              <td style={{ whiteSpace: 'nowrap' }}>
                <button className="inline-link" onClick={() => onOpenPath(a.project_root)}>Open</button>
                <button className="inline-link" style={{ color: 'var(--danger)' }} onClick={() => onDelete(a.path)}>Recycle</button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
};

export const DupesView: React.FC<{ drives: DriveInfo[]; onReveal: (p: string) => void }> = ({ drives, onReveal }) => {
  const [root, setRoot] = useState(drives[0]?.root ?? 'C:\\');
  const [minMB, setMinMB] = useState(10);
  const [data, setData] = useState<DupeReport | null>(null);
  const [loading, setLoading] = useState(false);

  const load = async (r = root, mb = minMB) => {
    setLoading(true);
    try {
      setData(await api.getDupes(r, mb));
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  return (
    <div className="content-scroll">
      <div className="tool-header">
        <div>
          <h2 className="tool-title">Duplicates</h2>
          <p className="tool-subtitle">
            {loading
              ? 'Comparing file sizes and SHA-256 checksums...'
              : data
              ? `${data.total_groups} groups, ${formatBytes(data.total_wasted_bytes)} wasted (min ${formatBytes(data.min_size_bytes)})`
              : ''}
          </p>
        </div>
        <div className="tool-actions">
          <select className="cmd-select" value={root} onChange={(e) => { setRoot(e.target.value); void load(e.target.value, minMB); }}>
            {drives.map((d) => <option key={d.root} value={d.root}>{d.root}</option>)}
          </select>
          <select className="cmd-select" value={minMB} onChange={(e) => { const m = Number(e.target.value); setMinMB(m); void load(root, m); }}>
            <option value={1}>Min 1 MB</option>
            <option value={5}>Min 5 MB</option>
            <option value={10}>Min 10 MB</option>
            <option value={50}>Min 50 MB</option>
          </select>
          <button className="cmd-btn" onClick={() => void load()} disabled={loading}>Rescan</button>
        </div>
      </div>
      {(data?.groups ?? []).map((g) => (
        <div className="dupe-group" key={g.sha256}>
          <div className="dupe-head">
            <span><strong>{formatBytes(g.size_bytes)}</strong> × {g.paths.length} copies</span>
            <span style={{ color: 'var(--tier-review)' }}>Wasted: {formatBytes(g.wasted_bytes)}</span>
          </div>
          {g.paths.map((p) => (
            <div className="dupe-path" key={p}>
              <span style={{ wordBreak: 'break-all', color: 'var(--text-secondary)' }}>{p}</span>
              <button className="inline-link" onClick={() => onReveal(p)}>Reveal</button>
            </div>
          ))}
        </div>
      ))}
    </div>
  );
};

export const CategoriesView: React.FC<{ drives: DriveInfo[] }> = ({ drives }) => {
  const [root, setRoot] = useState(drives[0]?.root ?? 'C:\\');
  const [data, setData] = useState<CategoriesReport | null>(null);
  const [loading, setLoading] = useState(false);

  const load = async (r = root) => {
    setLoading(true);
    try {
      setData(await api.getCategories(r));
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  return (
    <div className="content-scroll">
      <div className="tool-header">
        <div>
          <h2 className="tool-title">Storage Categories</h2>
          <p className="tool-subtitle">
            {loading
              ? 'Grouping files...'
              : data
              ? `${formatBytes(data.total_bytes)} across ${data.total_files.toLocaleString()} files under ${data.root}`
              : ''}
          </p>
        </div>
        <div className="tool-actions">
          <select className="cmd-select" value={root} onChange={(e) => { setRoot(e.target.value); void load(e.target.value); }}>
            {drives.map((d) => <option key={d.root} value={d.root}>{d.root}</option>)}
          </select>
          <button className="cmd-btn" onClick={() => void load()} disabled={loading}>Refresh</button>
        </div>
      </div>
      {(data?.categories ?? []).map((c) => (
        <div className="cat-row" key={c.name}>
          <div>
            <div>{c.name}</div>
            {c.note && <div className="muted" style={{ fontSize: 11.5 }}>{c.note}</div>}
          </div>
          <div className="cat-bar-track">
            <div className="cat-bar-fill" style={{ width: `${Math.max(1, c.share_pct)}%` }} />
          </div>
          <div style={{ textAlign: 'right' }}>{formatBytes(c.size_bytes)}</div>
          <div style={{ textAlign: 'right', color: 'var(--text-secondary)' }}>{c.share_pct.toFixed(1)}%</div>
          <div style={{ textAlign: 'right', color: 'var(--text-tertiary)', fontSize: 12 }}>{c.file_count.toLocaleString()}</div>
        </div>
      ))}
    </div>
  );
};

export const TidyView: React.FC<{ drives: DriveInfo[]; onReveal: (p: string) => void }> = ({ drives, onReveal }) => {
  const [root, setRoot] = useState(drives[0]?.root ?? 'C:\\');
  const [data, setData] = useState<TidyReport | null>(null);
  const [loading, setLoading] = useState(false);

  const load = async (r = root) => {
    setLoading(true);
    try {
      setData(await api.getTidy(r));
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  return (
    <div className="content-scroll">
      <div className="tool-header">
        <div>
          <h2 className="tool-title">Tidy Report</h2>
          <p className="tool-subtitle">
            {loading
              ? 'Checking for empty directories and broken shortcuts...'
              : data
              ? `${data.empty_dirs.length} empty directories, ${data.broken_shortcuts.length} broken shortcuts (read-only)`
              : ''}
          </p>
        </div>
        <div className="tool-actions">
          <select className="cmd-select" value={root} onChange={(e) => { setRoot(e.target.value); void load(e.target.value); }}>
            {drives.map((d) => <option key={d.root} value={d.root}>{d.root}</option>)}
          </select>
          <button className="cmd-btn" onClick={() => void load()} disabled={loading}>Refresh</button>
        </div>
      </div>

      {(data?.broken_shortcuts ?? []).length > 0 && (
        <div className="tier-group">
          <div className="tier-title"><span>Broken shortcuts</span></div>
          {data!.broken_shortcuts.map((b) => (
            <div className="dupe-path" key={b.path}>
              <div>
                <div>{b.path}</div>
                <div className="muted" style={{ fontSize: 11.5 }}>Missing target: {b.target}</div>
              </div>
              <button className="inline-link" onClick={() => onReveal(b.path)}>Reveal</button>
            </div>
          ))}
        </div>
      )}

      {(data?.empty_dirs ?? []).length > 0 && (
        <div className="tier-group">
          <div className="tier-title"><span>Empty directories</span></div>
          {data!.empty_dirs.map((d) => (
            <div className="dupe-path" key={d}>
              <span style={{ color: 'var(--text-secondary)' }}>{d}</span>
              <button className="inline-link" onClick={() => onReveal(d)}>Reveal</button>
            </div>
          ))}
        </div>
      )}
    </div>
  );
};
