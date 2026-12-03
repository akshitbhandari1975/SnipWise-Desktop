import { create, fromJson, toJson } from "@bufbuild/protobuf";
import {
  CreateFolderRequestSchema,
  LabelRequestSchema,
  LibrarySnapshotSchema,
  MoveSnipRequestSchema,
  RenameSnipRequestSchema,
  UpdateFlagRequestSchema,
} from "../../../packages/api-client/src/generated/snipwise/local/v1/library_pb";
import type { DemoSnip } from "./demo";

declare global {
  interface Window { __SNIPWISE__?: { token: string; shortcut: string } }
}

export const isNative = Boolean(window.__SNIPWISE__?.token);
const imageUrls = new Map<string, string>();
const imageDragData = new Map<string, string>();
export function dragImageDataURL(id: string): string | undefined { return imageDragData.get(id); }

export interface LocalSettings {
  theme: "light" | "dark" | "system";
  shortcut: string;
  retention: "never" | "1y" | "6m" | "1m";
  startAtLogin: boolean;
  mascotEnabled: boolean;
  /** A corner name, or sit:/hang:/free: placement written when the pal is dropped. */
  mascotCorner: string;
  syncMode: "manual" | "automatic";
  soundEnabled: boolean;
  pasteOnPick: boolean;
  inlineEnabled: boolean;
  inlineExcludedApps: string;
  activeShortcut: string;
}

export interface AccountStatus {
  signedIn: boolean;
  email?: string;
  userId?: string;
  deviceId?: string;
  deviceReady: boolean;
}

export async function accountStatus(): Promise<AccountStatus> {
  return (await (await request("/v1/account")).json()) as AccountStatus;
}
export async function newRecoveryPhrase(): Promise<string> {
  return ((await (await request("/v1/account/recovery", {})).json()) as { phrase: string }).phrase;
}
export async function registerAccount(email: string, password: string, recoveryPhrase: string): Promise<AccountStatus> {
  return (await (await request("/v1/account/register", { email, password, recoveryPhrase })).json()) as AccountStatus;
}
export async function loginAccount(email: string, password: string, recoveryPhrase: string): Promise<AccountStatus> {
  return (await (await request("/v1/account/login", { email, password, recoveryPhrase })).json()) as AccountStatus;
}
// A Google sign-in either finishes or pauses once for recovery words. The
// agent keeps that browser consent, so the retry does not reopen Google.
export type GoogleLoginResult =
  | { status: AccountStatus }
  | { needsRecovery: "create" | "enter"; message: string };
export async function loginGoogle(recoveryPhrase: string): Promise<GoogleLoginResult> {
  const response = await fetch("/v1/account/google", {
    method: "POST",
    headers: { Authorization: `Bearer ${window.__SNIPWISE__?.token ?? ""}`, "Content-Type": "application/json" },
    body: JSON.stringify({ recoveryPhrase }),
    cache: "no-store",
  });
  if (response.status === 428) {
    const body = (await response.json()) as { needsRecovery: "create" | "enter"; error: string };
    return { needsRecovery: body.needsRecovery, message: body.error };
  }
  if (!response.ok) throw new Error((await response.text()).trim() || "Google sign-in failed");
  return { status: (await response.json()) as AccountStatus };
}
export async function logoutAccount(): Promise<void> { await request("/v1/account/logout", {}); }

export interface DriveStatus { configured: boolean; connected: boolean }
export interface SyncResult { prepared: number; uploaded: number; downloaded: number; uploadedClips: number; downloadedClips: number; uploadedFolders: number; downloadedFolders: number }
export async function driveStatus(): Promise<DriveStatus> { return (await (await request("/v1/drive")).json()) as DriveStatus; }
export async function connectDrive(): Promise<void> { await request("/v1/drive/connect", {}); }
export interface SyncScope { folderId?: string; snipId?: string }
export async function runSync(scope: SyncScope = {}): Promise<SyncResult> {
  return (await (await request("/v1/sync/run", { folderId: scope.folderId ?? "", snipId: scope.snipId ?? "" })).json()) as SyncResult;
}
export interface SyncStatus { lastSyncAt: string; lastError: string; pending: number; running: boolean }
export async function syncStatus(): Promise<SyncStatus> { return (await (await request("/v1/sync/status")).json()) as SyncStatus; }
export interface UpdateStatus { available: boolean; version: string }
export async function updateStatus(): Promise<UpdateStatus> { return (await (await request("/v1/update")).json()) as UpdateStatus; }
export async function installUpdate(): Promise<void> { await request("/v1/update/install", {}); }
export interface SyncRun {
  id: number;
  finishedAt: string;
  scopeKind: "library" | "folder" | "clip";
  scopeName: string;
  outcome: "completed" | "failed";
  prepared: number;
  uploadedOps: number;
  downloadedOps: number;
  uploadedClips: number;
  downloadedClips: number;
  uploadedFolders: number;
  downloadedFolders: number;
  error: string;
}
export interface SyncRunItem { direction: "uploaded" | "downloaded"; entityKind: "clip" | "folder"; entityId: string; title: string }
export interface SyncPendingItem { entityKind: "clip" | "folder"; entityId: string; title: string }
export interface SyncHistory { runs: SyncRun[]; backlog: { clips: number; folders: number }; pendingItems: SyncPendingItem[] }
export async function syncHistory(): Promise<SyncHistory> {
  return (await (await request("/v1/sync/history")).json()) as SyncHistory;
}
export async function syncHistoryPending(offset: number): Promise<SyncPendingItem[]> {
  return ((await (await request(`/v1/sync/history/pending?offset=${offset}`)).json()) as { items: SyncPendingItem[] }).items;
}
export async function syncHistoryItems(runId: number, offset = 0): Promise<SyncRunItem[]> {
  return ((await (await request(`/v1/sync/history/${runId}/items?offset=${offset}`)).json()) as { items: SyncRunItem[] }).items;
}

export async function loadSettings(): Promise<LocalSettings> {
  return (await (await request("/v1/settings")).json()) as LocalSettings;
}

export async function saveSettings(settings: Omit<LocalSettings, "activeShortcut">): Promise<LocalSettings> {
  return (await (await request("/v1/settings", settings)).json()) as LocalSettings;
}

export async function cleanupHistory(): Promise<number> {
  const response = await request("/v1/cleanup", {});
  return ((await response.json()) as { removed: number }).removed;
}

async function request(path: string, body?: unknown): Promise<Response> {
  const response = await fetch(path, {
    method: body === undefined ? "GET" : "POST",
    headers: {
      Authorization: `Bearer ${window.__SNIPWISE__?.token ?? ""}`,
      ...(body === undefined ? {} : { "Content-Type": "application/json" }),
    },
    body: body === undefined ? undefined : JSON.stringify(body),
    cache: "no-store",
  });
  if (!response.ok) throw new Error((await response.text()).trim() || `Local agent error ${response.status}`);
  return response;
}

function age(timestamp: bigint): string {
  const seconds = Math.max(0, Math.floor((Date.now() - Number(timestamp)) / 1000));
  if (seconds < 60) return "Just now";
  if (seconds < 3600) return `${Math.floor(seconds / 60)} min ago`;
  if (seconds < 86400) return `${Math.floor(seconds / 3600)} hr ago`;
  return `${Math.floor(seconds / 86400)} days ago`;
}

export interface FolderItem { id: string; name: string; parentId: string; path: string; depth: number }

export async function loadLibrary(): Promise<{ snips: DemoSnip[]; folders: string[]; folderIds: Map<string, string>; folderItems: FolderItem[] }> {
  const response = await request("/v1/library");
  const snapshot = fromJson(LibrarySnapshotSchema, await response.json());
  const folderItems: FolderItem[] = [];
  const visited = new Set<string>();
  const walk = (parentId: string, path: string, depth: number) => {
    snapshot.folders.filter(folder => folder.parentId === parentId && !visited.has(folder.id))
      .sort((a, b) => a.name.localeCompare(b.name)).forEach(folder => {
        visited.add(folder.id);
        const nextPath = path ? `${path} / ${folder.name}` : folder.name;
        folderItems.push({ id: folder.id, name: folder.name, parentId, path: nextPath, depth });
        walk(folder.id, nextPath, depth + 1);
      });
  };
  walk("", "", 0);
  // An orphaned or cyclic parent from an older device remains visible as a root.
  for (const folder of snapshot.folders) if (!visited.has(folder.id)) {
    visited.add(folder.id);
    folderItems.push({ id: folder.id, name: folder.name, parentId: "", path: folder.name, depth: 0 });
    walk(folder.id, folder.name, 1);
  }
  const folderIds = new Map(folderItems.map(folder => [folder.path, folder.id]));
  const folderNames = new Map(folderItems.map(folder => [folder.id, folder.path]));
  const snips = snapshot.snips.filter(snip => ["text", "code", "link", "color", "image"].includes(snip.type)).map(snip => ({
    id: snip.id,
    type: snip.type as DemoSnip["type"],
    title: snip.title,
    content: snip.content,
	imageUrl: imageUrls.get(snip.id),
    source: "Clipboard",
    sourceKind: "system" as const,
    age: age(snip.createdAtMs),
    createdAtMs: Number(snip.createdAtMs),
    folder: folderNames.get(snip.folderId) ?? "Unfiled",
    labels: snip.labels,
    pinned: snip.pinned,
    favorite: snip.favorite,
  }));
	await Promise.all(snips.filter(snip => snip.type === "image" && !snip.imageUrl).map(async snip => {
		try {
			const response = await request(`/v1/snips/${encodeURIComponent(snip.id)}/asset`);
			const blob = await response.blob();
			const reader = new FileReader();
			const dataURL = await new Promise<string>((resolve, reject) => {
				reader.onload = () => resolve(String(reader.result));
				reader.onerror = () => reject(reader.error);
				reader.readAsDataURL(blob);
			});
			imageDragData.set(snip.id, dataURL);
			imageUrls.set(snip.id, dataURL);
			snip.imageUrl = dataURL;
		} catch { /* A missing asset leaves an explicit fallback preview. */ }
	}));
  return { snips, folders: ["Unfiled", ...folderItems.map(folder => folder.path)], folderIds, folderItems };
}

export async function createFolder(name: string, parentId = ""): Promise<void> {
  await request("/v1/folders", toJson(CreateFolderRequestSchema, create(CreateFolderRequestSchema, { name, parentId })));
}

export async function renameFolder(id: string, name: string): Promise<void> {
  await request(`/v1/folders/${encodeURIComponent(id)}/rename`, toJson(CreateFolderRequestSchema, create(CreateFolderRequestSchema, { name })));
}

export interface InlineShortcut { snipId: string; alias: string; snipIds: string[] }
export async function loadInlineShortcuts(): Promise<InlineShortcut[]> {
  return (await (await request("/v1/inline-shortcuts")).json()) as InlineShortcut[];
}
export interface InlineStatus { state: "on" | "off"; reason: string; attempts: number; expanded: number }
export async function loadInlineStatus(): Promise<InlineStatus> {
  return (await (await request("/v1/inline/status")).json()) as InlineStatus;
}
export async function saveInlineShortcut(id: string, alias: string, snipIds?: string[]): Promise<void> {
  await request(`/v1/snips/${encodeURIComponent(id)}/inline-shortcut`, { alias, ...(snipIds ? { snipIds } : {}) });
}

export async function changeFlag(id: string, action: "pin" | "favorite", value: boolean): Promise<void> {
  await request(`/v1/snips/${encodeURIComponent(id)}/${action}`, toJson(UpdateFlagRequestSchema, create(UpdateFlagRequestSchema, { value })));
}

export async function moveSnip(id: string, folderId: string): Promise<void> {
  await request(`/v1/snips/${encodeURIComponent(id)}/move`, toJson(MoveSnipRequestSchema, create(MoveSnipRequestSchema, { folderId })));
}

export async function renameSnip(id: string, title: string): Promise<void> {
  await request(`/v1/snips/${encodeURIComponent(id)}/rename`, toJson(RenameSnipRequestSchema, create(RenameSnipRequestSchema, { title })));
}

export async function changeLabel(id: string, action: "add-label" | "remove-label", label: string): Promise<void> {
  await request(`/v1/snips/${encodeURIComponent(id)}/${action}`, toJson(LabelRequestSchema, create(LabelRequestSchema, { label })));
}

export async function restoreSnip(id: string): Promise<void> {
  await request(`/v1/snips/${encodeURIComponent(id)}/restore`, {});
}

export async function copyImage(png: Blob): Promise<void> {
  const response = await fetch("/v1/clipboard/image", {
    method: "POST",
    headers: { Authorization: `Bearer ${window.__SNIPWISE__?.token ?? ""}`, "Content-Type": "image/png" },
    body: png,
    cache: "no-store",
  });
  if (!response.ok) throw new Error((await response.text()).trim() || "Could not copy image");
}

export async function copyText(value: string): Promise<void> {
  const response = await fetch("/v1/clipboard/text", {
    method: "POST",
    headers: { Authorization: `Bearer ${window.__SNIPWISE__?.token ?? ""}`, "Content-Type": "text/plain;charset=utf-8" },
    body: value,
    cache: "no-store",
  });
  if (!response.ok) throw new Error((await response.text()).trim() || "Could not copy text");
}

/** Copies a clip and, when paste-on-pick is on, pastes it into the app the dock was opened from. */
export async function pasteSnip(id: string): Promise<boolean> {
  if (new URLSearchParams(location.search).get("surface") === "island") await islandAction("close");
  return ((await (await request(`/v1/snips/${encodeURIComponent(id)}/paste`, {})).json()) as { pasted: boolean }).pasted;
}

export async function trashSnip(id: string): Promise<void> {
  await request(`/v1/snips/${encodeURIComponent(id)}/trash`, {});
}

// The native drag handle sits over every clip preview. It lets the host show
// the same copy ghost for text and images, and carry images as real files.
export function showDragHandle(id: string, surface: "shelf" | "dashboard", element: HTMLElement): void {
  const box = element.getBoundingClientRect();
  // Compact cards layer Pin/Favorite above the preview. The native drag
  // window must leave those actual HTML buttons reachable.
  const topLine = element.classList.contains("card-visual")
    ? element.closest(".snip-card")?.querySelector(".card-topline")?.getBoundingClientRect()
    : undefined;
  const top = Math.max(box.top, topLine?.bottom ?? box.top);
  const height = box.bottom - top;
  if (box.width < 8 || height < 8) return;
  const actualSurface = new URLSearchParams(location.search).get("surface") === "island" ? "island" : surface;
  void request("/v1/drag-handle", { surface: actualSurface, id, x: box.left, y: top, width: box.width, height }).catch(() => undefined);
}
export function hideDragHandle(): void {
  void request("/v1/drag-handle/hide", {}).catch(() => undefined);
}
export async function hideWindow(): Promise<void> { if (new URLSearchParams(location.search).get("surface") === "island") { await islandAction("close"); return; } await request("/v1/hide", {}); }
export async function openDashboard(): Promise<void> { await request("/v1/open-dashboard", {}); }
export async function openConversion(id: string): Promise<void> { await request(`/v1/open-conversion/${encodeURIComponent(id)}?surface=${new URLSearchParams(location.search).get("surface") ?? "shelf"}`, {}); }
export async function openShelf(): Promise<void> { await request("/v1/open-shelf", {}); }
export async function dockAction(action: "drag-start" | "drag-move" | "drag-end" | "top" | "bottom"): Promise<void> { await request(`/v1/dock/${action}`, {}); }
export async function dashboardAction(action: "drag" | "minimize" | "maximize" | "close"): Promise<void> { await request(`/v1/dashboard/${action}`, {}); }
export async function conversionAction(action: "drag" | "minimize" | "close"): Promise<void> { if (new URLSearchParams(location.search).get("surface") === "island") { if (action === "close") await islandAction("compact"); return; } await request(`/v1/conversion/${action}`, {}); }

export async function islandAction(action: "ready" | "open" | "close" | "preview" | "compact" | "motion-off" | "motion-on"): Promise<void> {
  if (isNative) await request(`/v1/island/${action}`, {});
}
