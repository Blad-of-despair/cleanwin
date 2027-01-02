export interface QuickFolder {
  label: string;
  path: string;
  kind: string;
}

export interface AppInfo {
  elevated: boolean;
  username: string;
  prefer_dark: boolean;
  quick_folders: QuickFolder[];
}

export interface DriveInfo {
  letter: string;
  root: string;
  label: string;
  file_system: string;
  drive_type: string;
  total_bytes: number;
  free_bytes: number;
  used_bytes: number;
  used_pct: number;
  indexed: boolean;
  index_files: number;
  index_built_at?: string;
  smart_indexed?: boolean;
  smart_index_scope?: string;
  smart_index_files?: number;
}

export interface DirItem {
  name: string;
  path: string;
  is_dir: boolean;
  size_bytes: number;
  mod_time_ms: number;
  ext: string;
  hidden?: boolean;
  reparse?: boolean;
  cloud?: boolean;
}

export interface SearchHit {
  path: string;
  name: string;
  is_dir: boolean;
  size_bytes: number;
  mod_time_ns?: number;
}

export interface SearchResult {
  root: string;
  query: string;
  total_matches: number;
  search_ms: number;
  hits: SearchHit[];
  scope_dir?: string;
  index_scope?: string;
  has_full_index?: boolean;
  is_os_drive?: boolean;
  live_matches?: number;
  can_auto_refresh?: boolean;
}

export interface RuleInfo {
  id: string;
  name: string;
  tier: 'safe' | 'cache' | 'review' | 'protected';
  action: string;
  min_age_hours?: number;
  rebuild_note?: string;
  command_hint?: string;
}

export interface MatchTarget {
  path: string;
  reclaim_bytes: number;
  file_count: number;
  skipped_bytes?: number;
  skipped_files?: number;
  blocked_by?: string;
}

export interface Finding {
  rule: RuleInfo;
  targets: MatchTarget[];
  reclaim_bytes: number;
  skipped_bytes?: number;
  file_count: number;
  blocked?: boolean;
  blocked_note?: string;
}

export interface QuickBloatSummary {
  elapsed_ms: number;
  safe_bytes: number;
  cache_bytes: number;
  review_bytes: number;
  findings: Finding[];
}

export interface CleanSummary {
  dry_run: boolean;
  recycled?: boolean;
  deleted_bytes: number;
  deleted_files: number;
  skipped_bytes?: number;
  audit_log_path?: string;
}

export interface AppUsage {
  name: string;
  publisher?: string;
  version?: string;
  reported_bytes: number;
  program_bytes: number;
  data_bytes: number;
  actual_bytes: number;
  diff_bytes: number;
  program_path?: string;
  data_paths?: string[];
}

export interface AppsReport {
  root: string;
  elapsed_ms: number;
  total_reported_bytes: number;
  total_actual_bytes: number;
  app_count: number;
  missing_reported_count: number;
  apps: AppUsage[];
}

export interface CategorySummary {
  name: string;
  size_bytes: number;
  file_count: number;
  share_pct: number;
  note?: string;
}

export interface CategoriesReport {
  root: string;
  total_bytes: number;
  total_files: number;
  categories: CategorySummary[];
}

export interface ProjectArtifact {
  project_root: string;
  kind: string;
  path: string;
  size_bytes: number;
  file_count: number;
  age_days: number;
  stale: boolean;
}

export interface ProjectsReport {
  root: string;
  older_than_days: number;
  total_bytes: number;
  stale_bytes: number;
  artifacts: ProjectArtifact[];
}

export interface DupeGroup {
  sha256: string;
  size_bytes: number;
  wasted_bytes: number;
  paths: string[];
}

export interface DupeReport {
  root: string;
  min_size_bytes: number;
  total_groups: number;
  total_wasted_bytes: number;
  elapsed_ms: number;
  groups: DupeGroup[];
}

export interface TidyReport {
  root: string;
  empty_dirs: string[];
  broken_shortcuts: { path: string; target: string }[];
}

export interface TransferReq {
  sources: string[];
  dest_dir: string;
  move: boolean;
  engine: 'win32' | 'robocopy';
  conflict: 'skip' | 'overwrite' | 'rename';
  workers: number;
  verify: boolean;
}

export interface TransferEvent {
  id: string;
  label: string;
  src: string;
  dst: string;
  mode: string;
  files_done: number;
  total_files: number;
  bytes_done: number;
  total_bytes: number;
  bytes_per_sec: number;
  eta_sec: number;
  done: boolean;
  cancelled?: boolean;
  error?: string;
  elapsed_ms?: number;
  skipped?: number;
  failed?: number;
}

export interface ShellDevice {
  name: string;
  type: string;
  path: string;
  kind: 'phone' | 'network' | 'virtual';
  is_folder: boolean;
  open_local: boolean;
}

export interface ItemProperties {
  name: string;
  path: string;
  parent: string;
  is_dir: boolean;
  size_bytes: number;
  file_count: number;
  dir_count: number;
  created_ms: number;
  modified_ms: number;
  attrs: string[];
}

export interface TextFileContent {
  path: string;
  name: string;
  content: string;
  size_bytes: number;
}

export type ViewKind =
  | 'thispc'
  | 'folder'
  | 'shellfolder'
  | 'search'
  | 'cleanup'
  | 'apps'
  | 'projects'
  | 'dupes'
  | 'categories'
  | 'tidy';

export interface TabState {
  id: string;
  view: ViewKind;
  path: string;
  searchQuery: string;
  searchRoot: string;
  searchScopeDir?: string;
  history: { view: ViewKind; path: string; searchQuery?: string; searchRoot?: string; searchScopeDir?: string }[];
  historyIdx: number;
}

export type ViewMode = 'xl' | 'lg' | 'md' | 'sm' | 'list' | 'details' | 'tiles';
