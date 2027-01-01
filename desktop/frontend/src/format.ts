export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
  if (bytes < 1024) return `${Math.round(bytes)} B`;
  const units = ['KB', 'MB', 'GB', 'TB', 'PB'];
  let val = bytes / 1024;
  let i = 0;
  while (val >= 1024 && i < units.length - 1) {
    val /= 1024;
    i++;
  }
  if (val >= 100) return `${val.toFixed(0)} ${units[i]}`;
  if (val >= 10) return `${val.toFixed(1)} ${units[i]}`;
  return `${val.toFixed(2)} ${units[i]}`;
}

export function formatSignedBytes(diff: number): string {
  if (diff === 0) return '0 B';
  return diff > 0 ? `+${formatBytes(diff)}` : `-${formatBytes(-diff)}`;
}

export function formatDate(ms: number): string {
  if (!ms || ms <= 0) return '';
  const d = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function formatRelativeTime(iso?: string): string {
  if (!iso) return 'Not indexed';
  const diffSec = Math.max(0, Math.floor((Date.now() - new Date(iso).getTime()) / 1000));
  if (diffSec < 60) return 'Indexed just now';
  const mins = Math.floor(diffSec / 60);
  if (mins < 60) return `Indexed ${mins}m ago`;
  const hrs = Math.floor(mins / 60);
  if (hrs < 24) return `Indexed ${hrs}h ago`;
  return `Indexed ${Math.floor(hrs / 24)}d ago`;
}

export function formatETA(sec: number): string {
  if (!Number.isFinite(sec) || sec <= 0) return '';
  if (sec < 60) return `${Math.ceil(sec)}s left`;
  const m = Math.floor(sec / 60);
  const s = Math.ceil(sec % 60);
  return `${m}m ${s}s left`;
}

export function fileTypeLabel(isDir: boolean, ext: string): string {
  if (isDir) return 'File folder';
  if (!ext) return 'File';
  const clean = ext.replace(/^\./, '').toUpperCase();
  const known: Record<string, string> = {
    EXE: 'Application',
    MSI: 'Windows Installer',
    DLL: 'Application extension',
    PDF: 'PDF Document',
    ZIP: 'Compressed folder',
    '7Z': '7-Zip Archive',
    RAR: 'RAR Archive',
    ISO: 'Disc Image',
    JSON: 'JSON File',
    MD: 'Markdown File',
    TXT: 'Text Document',
    GO: 'Go Source',
    TS: 'TypeScript Source',
    TSX: 'TypeScript React',
    JS: 'JavaScript Source',
    PY: 'Python Source',
    PNG: 'PNG Image',
    JPG: 'JPEG Image',
    JPEG: 'JPEG Image',
    WEBP: 'WebP Image',
    MP4: 'MP4 Video',
    MKV: 'MKV Video',
    MP3: 'MP3 Audio',
    LNK: 'Shortcut',
  };
  return known[clean] ?? `${clean} File`;
}

export function driveRootOf(path: string): string {
  if (!path) return 'C:\\';
  const m = path.match(/^([A-Za-z]:)/);
  return m ? `${m[1].toUpperCase()}\\` : 'C:\\';
}

export function parentDirOf(path: string): string {
  const clean = path.replace(/[\\/]+$/, '');
  if (/^[A-Za-z]:$/.test(clean)) return '';
  const idx = Math.max(clean.lastIndexOf('\\'), clean.lastIndexOf('/'));
  if (idx <= 0) return '';
  const parent = clean.slice(0, idx);
  return /^[A-Za-z]:$/.test(parent) ? `${parent}\\` : parent;
}

export function baseNameOf(path: string): string {
  const clean = path.replace(/[\\/]+$/, '');
  if (/^[A-Za-z]:$/.test(clean)) return clean;
  const idx = Math.max(clean.lastIndexOf('\\'), clean.lastIndexOf('/'));
  return idx >= 0 ? clean.slice(idx + 1) : clean;
}

export function splitBreadcrumbs(path: string): { label: string; path: string }[] {
  const clean = path.replace(/[\\/]+$/, '');
  const parts = clean.split('\\').filter(Boolean);
  const crumbs: { label: string; path: string }[] = [];
  let acc = '';
  for (let i = 0; i < parts.length; i++) {
    const seg = parts[i];
    if (i === 0 && /^[A-Za-z]:$/.test(seg)) {
      acc = `${seg}\\`;
      crumbs.push({ label: seg, path: acc });
    } else {
      acc = acc.endsWith('\\') ? `${acc}${seg}` : `${acc}\\${seg}`;
      crumbs.push({ label: seg, path: acc });
    }
  }
  return crumbs;
}
