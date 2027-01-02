import React from 'react';

interface IconProps {
  size?: number;
  className?: string;
}

export const CleanWinLogo: React.FC<IconProps> = ({ size = 20, className }) => (
  <svg width={size} height={size} viewBox="0 0 256 256" className={className} role="img" aria-label="CleanWin">
    <defs>
      <clipPath id="cw-ui-tl">
        <polygon points="0,0 236,0 0,236" />
      </clipPath>
      <clipPath id="cw-ui-br">
        <polygon points="248,0 256,0 256,256 0,256" />
      </clipPath>
    </defs>
    <rect x="8" y="8" width="240" height="240" rx="58" ry="58" fill="#182028" />
    <g clipPath="url(#cw-ui-tl)">
      <path d="M44 76 C44 67 51 60 60 60 H94 C100 60 105 63 109 68 L117 77 H186 C195 77 202 84 202 93 V166 C202 175 195 182 186 182 H60 C51 182 44 175 44 166 Z" fill="#00B0DE" />
      <rect x="58" y="89" width="124" height="68" rx="7" fill="#FFFFFF" />
      <path d="M58 103 C59 98 63 95 69 95 H192 L177 171 C175 178 169 182 162 182 H54 C47 182 43 176 44 169 Z" fill="#00CAA6" />
    </g>
    <g clipPath="url(#cw-ui-br)">
      <polygon points="150,104 232,104 146,190 64,190" fill="#10AF70" />
      <polygon points="149,114 177,114 148,143 120,143" fill="#FFFFFF" />
      <polygon points="185,114 213,114 184,143 156,143" fill="#FFFFFF" />
      <polygon points="112,151 140,151 111,180 83,180" fill="#FFFFFF" />
      <polygon points="148,151 176,151 147,180 119,180" fill="#FFFFFF" />
    </g>
  </svg>
);

export const FolderIcon: React.FC<IconProps> = ({ size = 16, className }) => (
  <svg width={size} height={size} viewBox="0 0 20 20" className={className} aria-hidden="true">
    <path d="M2 5.2A1.7 1.7 0 0 1 3.7 3.5h3.56c.48 0 .93.2 1.25.55L9.8 5.4h6.5A1.7 1.7 0 0 1 18 7.1v7.7a1.7 1.7 0 0 1-1.7 1.7H3.7A1.7 1.7 0 0 1 2 14.8V5.2Z" fill="#00B0DE" />
    <rect x="3.4" y="6.6" width="13.2" height="5" rx="0.9" fill="#FFFFFF" />
    <path d="M2 8h16v6.8a1.7 1.7 0 0 1-1.7 1.7H3.7A1.7 1.7 0 0 1 2 14.8V8Z" fill="#00CAA6" />
    <path d="M2 8h16v0.8H2z" fill="rgba(255,255,255,0.28)" />
  </svg>
);

export const DriveIcon: React.FC<IconProps & { critical?: boolean }> = ({ size = 36, critical }) => (
  <svg width={size} height={size} viewBox="0 0 40 40" aria-hidden="true">
    <rect x="4" y="13" width="32" height="17" rx="3" fill="#2c3a47" />
    <path d="M7 13h26l2.5 10.5H4.5L7 13Z" fill="#465869" />
    <rect x="4" y="23" width="32" height="7" rx="2.5" fill="#182028" />
    <rect x="8" y="25.5" width="4.5" height="2" rx="1" fill={critical ? '#ff6b6b' : '#00CAA6'} />
    <rect x="14.5" y="25.5" width="17.5" height="2" rx="1" fill="#0f151b" />
    <rect x="4.5" y="13" width="31" height="1" fill="rgba(255,255,255,0.25)" />
  </svg>
);

export const DriveMiniIcon: React.FC<IconProps> = ({ size = 16 }) => (
  <svg width={size} height={size} viewBox="0 0 16 16" fill="none" aria-hidden="true">
    <rect x="1.5" y="5" width="13" height="7" rx="1.5" stroke="currentColor" strokeWidth="1.25" />
    <path d="M2.5 5 4 2.5h8L13.5 5" stroke="currentColor" strokeWidth="1.2" strokeLinejoin="round" />
    <circle cx="11.5" cy="8.5" r="1" fill="#00CAA6" />
  </svg>
);

export const ComputerIcon: React.FC<IconProps> = ({ size = 16 }) => (
  <svg width={size} height={size} viewBox="0 0 16 16" fill="none" aria-hidden="true">
    <rect x="1.75" y="2.5" width="12.5" height="8.5" rx="1.25" stroke="currentColor" strokeWidth="1.25" />
    <path d="M5.5 13.5h5M8 11v2.5" stroke="currentColor" strokeWidth="1.25" strokeLinecap="round" />
  </svg>
);

export const FileGlyph: React.FC<{ ext: string; size?: number }> = ({ ext, size = 16 }) => {
  let stripe = '#8a94a0';
  if (['.go', '.ts', '.tsx', '.js', '.jsx', '.py', '.rs', '.json', '.md'].includes(ext)) stripe = '#4cc2ff';
  else if (['.zip', '.7z', '.rar', '.tar', '.gz', '.iso'].includes(ext)) stripe = '#d99b26';
  else if (['.pdf'].includes(ext)) stripe = '#e05a47';
  else if (['.png', '.jpg', '.jpeg', '.webp', '.gif', '.svg'].includes(ext)) stripe = '#52b788';
  else if (['.mp4', '.mkv', '.mov', '.mp3', '.wav'].includes(ext)) stripe = '#9c8ade';
  else if (['.exe', '.msi', '.dll'].includes(ext)) stripe = '#5aa2e6';
  return (
    <svg width={size} height={size} viewBox="0 0 16 16" fill="none" aria-hidden="true">
      <path d="M3.5 1.8h5.8L12.5 5v9.2a.8.8 0 0 1-.8.8H3.5a.8.8 0 0 1-.8-.8V2.6a.8.8 0 0 1 .8-.8Z" fill="var(--doc-bg)" stroke="var(--doc-border)" strokeWidth="1" />
      <path d="M9.2 1.8V5h3.3" stroke="var(--doc-border)" strokeWidth="1" />
      <rect x="4.6" y="7.6" width="6.8" height="1.4" rx="0.7" fill={stripe} />
      <rect x="4.6" y="10.4" width="4.8" height="1.3" rx="0.65" fill="var(--doc-line)" />
    </svg>
  );
};

export const NavIcon: React.FC<{ kind: string; size?: number }> = ({ kind, size = 16 }) => {
  const s = { width: size, height: size, viewBox: '0 0 16 16', fill: 'none', stroke: 'currentColor', strokeWidth: 1.25, strokeLinecap: 'round' as const, strokeLinejoin: 'round' as const };
  switch (kind) {
    case 'downloads':
      return <svg {...s}><path d="M8 2.2v7.6m0 0-3-3m3 3 3-3M2.8 12.8h10.4" /></svg>;
    case 'documents':
      return <svg {...s}><path d="M3.5 2h6l3 3v9H3.5z" /><path d="M9.2 2v3h3M5.5 8.5h5M5.5 11h3.5" /></svg>;
    case 'desktop':
      return <svg {...s}><rect x="1.8" y="2.5" width="12.4" height="8.5" rx="1.2" /><path d="M5.5 13.5h5M8 11v2.5" /></svg>;
    case 'pictures':
      return <svg {...s}><rect x="2" y="2.5" width="12" height="11" rx="1.3" /><circle cx="5.6" cy="6" r="1.1" /><path d="m2.5 11.5 3.6-3.2 2.7 2.4 2.1-1.9 2.6 2.7" /></svg>;
    case 'videos':
      return <svg {...s}><rect x="1.8" y="3.5" width="9" height="9" rx="1.2" /><path d="m10.8 6.5 3.4-2v7l-3.4-2" /></svg>;
    case 'music':
      return <svg {...s}><path d="M6.5 11.8V3.5l6.5-1.3v8.2" /><circle cx="4.7" cy="11.8" r="1.8" /><circle cx="11.2" cy="10.5" r="1.8" /></svg>;
    case 'cleanup':
      return <svg {...s}><path d="M3 13.5h10M5.2 13.5l1.6-6.2M8 13.5l.8-6.2M10.8 13.5l-.5-6.2M4.5 7.3h7l-.8-2.2H5.3zM8 2.2v2.9" /></svg>;
    case 'apps':
      return <svg {...s}><rect x="2.2" y="2.2" width="4.8" height="4.8" rx="1" /><rect x="9" y="2.2" width="4.8" height="4.8" rx="1" /><rect x="2.2" y="9" width="4.8" height="4.8" rx="1" /><rect x="9" y="9" width="4.8" height="4.8" rx="1" /></svg>;
    case 'projects':
      return <svg {...s}><path d="M5.5 5 2.5 8l3 3M10.5 5l3 3-3 3M9 3.5l-2 9" /></svg>;
    case 'dupes':
      return <svg {...s}><rect x="5.5" y="5.5" width="8" height="8" rx="1.2" /><path d="M10.5 5.5V3.7A1.2 1.2 0 0 0 9.3 2.5H3.7a1.2 1.2 0 0 0-1.2 1.2v5.6a1.2 1.2 0 0 0 1.2 1.2h1.8" /></svg>;
    case 'categories':
      return <svg {...s}><path d="M8 2v6h6A6 6 0 1 1 8 2Z" /><path d="M10 1.8A6 6 0 0 1 14.2 6H10z" /></svg>;
    case 'tidy':
      return <svg {...s}><path d="M2.5 4.2h11M2.5 8h7.5M2.5 11.8h5M10.5 11.2l1.4 1.4 2.4-3" /></svg>;
    default:
      return <FolderIcon size={size} />;
  }
};

export const BackIcon = () => (
  <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round"><path d="M13 8H3.5m0 0L7.5 4m-4 4 4 4" /></svg>
);
export const ForwardIcon = () => (
  <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round"><path d="M3 8h9.5m0 0L8.5 4m4 4-4 4" /></svg>
);
export const UpIcon = () => (
  <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round"><path d="M8 13V3.5m0 0L4 7.5m4-4 4 4" /></svg>
);
export const RefreshIcon = () => (
  <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.35" strokeLinecap="round" strokeLinejoin="round"><path d="M13.2 8A5.2 5.2 0 1 1 11.6 4.2L13.5 6m0-3.2V6h-3.2" /></svg>
);
export const SearchIcon = () => (
  <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.35" strokeLinecap="round"><circle cx="7" cy="7" r="4.5" /><path d="m10.5 10.5 3.3 3.3" /></svg>
);
export const PlusIcon = () => (
  <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round"><path d="M8 3v10M3 8h10" /></svg>
);
export const ChevronRightIcon = () => (
  <svg width="11" height="11" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round"><path d="m6 3.5 4.5 4.5L6 12.5" /></svg>
);
export const CutIcon = () => (
  <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.25" strokeLinecap="round" strokeLinejoin="round"><circle cx="4.5" cy="11.5" r="2" /><circle cx="11.5" cy="11.5" r="2" /><path d="M5.9 10.1 12 3M10.1 10.1 4 3" /></svg>
);
export const CopyIcon = () => (
  <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.25" strokeLinecap="round" strokeLinejoin="round"><rect x="5.5" y="5.5" width="8" height="8.2" rx="1.2" /><path d="M10.5 5.5V3.4A1.1 1.1 0 0 0 9.4 2.3H3.6a1.1 1.1 0 0 0-1.1 1.1v6.1a1.1 1.1 0 0 0 1.1 1.1h1.9" /></svg>
);
export const PasteIcon = () => (
  <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.25" strokeLinecap="round" strokeLinejoin="round"><rect x="3" y="3.5" width="10" height="10.5" rx="1.2" /><path d="M6 3.5V2.3h4v1.2M6 7.5h4M6 10h4" /></svg>
);
export const RenameIcon = () => (
  <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.25" strokeLinecap="round" strokeLinejoin="round"><path d="M2.5 11.5h11M4.5 9.2l6.2-6.2 2.3 2.3-6.2 6.2H4.5z" /></svg>
);
export const TrashIcon = () => (
  <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.25" strokeLinecap="round" strokeLinejoin="round"><path d="M2.8 4.2h10.4M6 4.2V2.6h4v1.6M4.2 4.2l.7 9.2h6.2l.7-9.2M6.7 7v4M9.3 7v4" /></svg>
);
export const SunMoonIcon = () => (
  <svg width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.25" strokeLinecap="round"><path d="M12.8 10.2A5.3 5.3 0 0 1 5.8 3.2a5.5 5.5 0 1 0 7 7Z" /></svg>
);
export const CloseIcon = () => (
  <svg width="10" height="10" viewBox="0 0 10 10" fill="none" stroke="currentColor" strokeWidth="1.1"><path d="M1 1l8 8M9 1 1 9" /></svg>
);
export const MinIcon = () => (
  <svg width="10" height="10" viewBox="0 0 10 10" fill="none" stroke="currentColor" strokeWidth="1.1"><path d="M1 5h8" /></svg>
);
export const MaxIcon = () => (
  <svg width="10" height="10" viewBox="0 0 10 10" fill="none" stroke="currentColor" strokeWidth="1.1"><rect x="1.2" y="1.2" width="7.6" height="7.6" /></svg>
);

export const PhoneIcon: React.FC<IconProps> = ({ size = 34 }) => (
  <svg width={size} height={size} viewBox="0 0 40 40" aria-hidden="true">
    <rect x="11" y="4" width="18" height="32" rx="3.2" fill="#4f5862" stroke="#85929f" strokeWidth="1" />
    <rect x="13" y="7.5" width="14" height="23" rx="1.4" fill="#1e2a38" />
    <rect x="13" y="7.5" width="14" height="10" rx="1.4" fill="#2e6da4" opacity="0.45" />
    <rect x="17.5" y="5.6" width="5" height="0.9" rx="0.45" fill="#9fb0c0" />
    <circle cx="20" cy="33.2" r="1.2" fill="#9fb0c0" />
  </svg>
);

export const NetworkDriveIcon: React.FC<IconProps & { disconnected?: boolean }> = ({ size = 34, disconnected }) => (
  <svg width={size} height={size} viewBox="0 0 40 40" aria-hidden="true">
    <rect x="5" y="11" width="30" height="14" rx="2.5" fill={disconnected ? '#4e555c' : '#2c3a47'} />
    <path d="M8 11h24l2 8H6l2-8Z" fill={disconnected ? '#6b727a' : '#465869'} />
    <rect x="5" y="19" width="30" height="6" rx="2" fill="#182028" />
    <path d="M20 25v6M11 31h18" stroke={disconnected ? '#9a9a9a' : '#10AF70'} strokeWidth="2.2" strokeLinecap="round" />
    <circle cx="20" cy="31" r="2.2" fill={disconnected ? '#e05252' : '#00CAA6'} />
  </svg>
);
