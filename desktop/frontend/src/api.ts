import type {
  AppInfo,
  AppsReport,
  CategoriesReport,
  CleanSummary,
  DirItem,
  DriveInfo,
  DupeReport,
  ItemProperties,
  ProjectsReport,
  QuickBloatSummary,
  SearchResult,
  ShellDevice,
  TextFileContent,
  TidyReport,
  TransferReq,
} from './types';

interface WailsAppBridge {
  WindowMinimize(): Promise<void>;
  WindowToggleMaximize(): Promise<boolean>;
  WindowClose(): Promise<void>;
  GetAppInfo(): Promise<AppInfo>;
  RelaunchAsAdmin(): Promise<void>;
  CheckAdminRequired(path: string): Promise<{ required: boolean; reason?: string }>;
  CancelPendingThumbnails(): Promise<void>;
  GetThumbnail(path: string, size: number): Promise<string>;
  ListDrives(): Promise<DriveInfo[]>;
  RefreshDrives(includeDevices: boolean): Promise<void>;
  GetCachedQuickBloat(): Promise<QuickBloatSummary | null>;
  ListShellDevices(): Promise<ShellDevice[]>;
  ListShellFolder(shellPath: string): Promise<DirItem[]>;
  ListDir(path: string): Promise<DirItem[]>;
  OpenPath(path: string): Promise<void>;
  OpenInExplorer(path: string): Promise<void>;
  OpenWithDialog(path: string): Promise<void>;
  OpenNativeProperties(path: string): Promise<void>;
  OpenTerminal(dir: string): Promise<void>;
  GetProperties(path: string): Promise<ItemProperties>;
  ComputeFileHash(path: string): Promise<string>;
  ReadTextFile(path: string): Promise<TextFileContent>;
  WriteTextFile(path: string, content: string): Promise<void>;
  RevealInExplorer(path: string): Promise<void>;
  CreateFolder(parent: string, name: string): Promise<string>;
  RenameItem(oldPath: string, newName: string): Promise<string>;
  DeleteItems(paths: string[], permanent: boolean): Promise<{ deleted?: string[]; errors?: Record<string, string> }>;
  BuildIndex(root: string): Promise<string>;
  RefreshSmartIndex(root: string): Promise<string>;
  RefreshFolderIndex(dir: string): Promise<string>;
  CancelIndexing(): Promise<void>;
  SearchDrive(query: string, root: string, ext: string, kind: string, liveDir: string, limit: number): Promise<SearchResult>;
  StartTransfer(req: TransferReq): Promise<string[]>;
  CancelTransfer(id: string): Promise<void>;
  ScanQuickBloat(): Promise<QuickBloatSummary>;
  ApplyClean(ruleIDs: string[], recycle: boolean): Promise<CleanSummary>;
  GetApps(root: string, includeMSIX: boolean): Promise<AppsReport>;
  GetCategories(root: string): Promise<CategoriesReport>;
  GetProjects(root: string, olderThanDays: number): Promise<ProjectsReport>;
  GetDupes(root: string, minSizeMB: number): Promise<DupeReport>;
  GetTidy(root: string): Promise<TidyReport>;
  PickFolder(title: string): Promise<string>;
}

declare global {
  interface Window {
    go?: { main?: { App?: WailsAppBridge } };
    runtime?: {
      EventsOn: (event: string, cb: (data: unknown) => void) => () => void;
      OnFileDrop?: (cb: (x: number, y: number, paths: string[]) => void, useDropTarget: boolean) => void;
      OnFileDropOff?: () => void;
    };
  }
}

function getApp(): WailsAppBridge {
  const bridge = window.go?.main?.App;
  if (!bridge) {
    throw new Error('CleanWin backend bridge unavailable (run inside cleanwin-explorer.exe)');
  }
  return bridge;
}

export const api = {
  minimize: () => getApp().WindowMinimize(),
  toggleMaximize: () => getApp().WindowToggleMaximize(),
  close: () => getApp().WindowClose(),
  getAppInfo: () => getApp().GetAppInfo(),
  relaunchAsAdmin: () => getApp().RelaunchAsAdmin(),
  checkAdminRequired: (path: string) => getApp().CheckAdminRequired(path),
  cancelPendingThumbnails: () => getApp().CancelPendingThumbnails(),
  getThumbnail: (path: string, size = 256) => getApp().GetThumbnail(path, size),
  listDrives: () => getApp().ListDrives(),
  refreshDrives: (includeDevices = false) => getApp().RefreshDrives(includeDevices),
  getCachedQuickBloat: () => getApp().GetCachedQuickBloat(),
  listShellDevices: () => getApp().ListShellDevices(),
  listShellFolder: (shellPath: string) => getApp().ListShellFolder(shellPath),
  listDir: (path: string) => getApp().ListDir(path),
  openPath: (path: string) => getApp().OpenPath(path),
  openInExplorer: (path: string) => getApp().OpenInExplorer(path),
  openWithDialog: (path: string) => getApp().OpenWithDialog(path),
  openNativeProperties: (path: string) => getApp().OpenNativeProperties(path),
  openTerminal: (dir: string) => getApp().OpenTerminal(dir),
  getProperties: (path: string) => getApp().GetProperties(path),
  computeFileHash: (path: string) => getApp().ComputeFileHash(path),
  readTextFile: (path: string) => getApp().ReadTextFile(path),
  writeTextFile: (path: string, content: string) => getApp().WriteTextFile(path, content),
  revealInExplorer: (path: string) => getApp().RevealInExplorer(path),
  createFolder: (parent: string, name: string) => getApp().CreateFolder(parent, name),
  renameItem: (oldPath: string, newName: string) => getApp().RenameItem(oldPath, newName),
  deleteItems: (paths: string[], permanent = false) => getApp().DeleteItems(paths, permanent),
  buildIndex: (root: string) => getApp().BuildIndex(root),
  refreshSmartIndex: (root: string) => getApp().RefreshSmartIndex(root),
  refreshFolderIndex: (dir: string) => getApp().RefreshFolderIndex(dir),
  cancelIndexing: () => getApp().CancelIndexing(),
  searchDrive: (query: string, root: string, ext = '', kind = '', liveDir = '', limit = 300) =>
    getApp().SearchDrive(query, root, ext, kind, liveDir, limit),
  startTransfer: (req: TransferReq) => getApp().StartTransfer(req),
  cancelTransfer: (id: string) => getApp().CancelTransfer(id),
  scanQuickBloat: () => getApp().ScanQuickBloat(),
  applyClean: (ruleIDs: string[], recycle: boolean) => getApp().ApplyClean(ruleIDs, recycle),
  getApps: (root: string, includeMSIX: boolean) => getApp().GetApps(root, includeMSIX),
  getCategories: (root: string) => getApp().GetCategories(root),
  getProjects: (root: string, olderThanDays = 14) => getApp().GetProjects(root, olderThanDays),
  getDupes: (root: string, minSizeMB = 5) => getApp().GetDupes(root, minSizeMB),
  getTidy: (root: string) => getApp().GetTidy(root),
  pickFolder: (title: string) => getApp().PickFolder(title),
};

export function onEvent<T>(name: string, cb: (data: T) => void): () => void {
  const rt = window.runtime;
  if (!rt?.EventsOn) return () => {};
  return rt.EventsOn(name, (raw) => cb(raw as T));
}

export function onFileDrop(cb: (x: number, y: number, paths: string[]) => void): () => void {
  const rt = window.runtime;
  if (!rt?.OnFileDrop) return () => {};
  rt.OnFileDrop(cb, false);
  return () => {
    rt.OnFileDropOff?.();
  };
}
