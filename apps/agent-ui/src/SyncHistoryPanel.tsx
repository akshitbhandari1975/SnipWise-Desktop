import { useEffect, useState } from "react";
import { Check, ChevronDown, Clock3, CloudOff, CloudUpload, Folder, RefreshCw, X } from "lucide-react";
import { syncHistory, syncHistoryItems, syncHistoryPending, type SyncHistory, type SyncPendingItem, type SyncRun, type SyncRunItem } from "./native";

function countLabel(count: number, noun: string): string {
  return `${count} ${noun}${count === 1 ? "" : "s"}`;
}

function RunDetails({ run }: { run: SyncRun }) {
  const [open, setOpen] = useState(false);
  const [items, setItems] = useState<SyncRunItem[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const total = run.uploadedClips + run.downloadedClips + run.uploadedFolders + run.downloadedFolders;
  const folders = run.uploadedFolders + run.downloadedFolders;
  async function load(offset: number) {
    setLoading(true);
    setError("");
    try {
      const next = await syncHistoryItems(run.id, offset);
      setItems(current => offset === 0 ? next : [...current, ...next]);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Could not load this run's items.");
    } finally {
      setLoading(false);
    }
  }
  return <article className={`sync-run ${run.outcome === "failed" ? "is-failed" : ""}`}>
    <button type="button" className="sync-run-summary" aria-expanded={open} onClick={() => { setOpen(value => !value); if (!open && items.length === 0 && total > 0) void load(0); }}>
      <span className="sync-run-icon">{run.outcome === "failed" ? <CloudOff size={16} /> : <Check size={16} />}</span>
      <span className="sync-run-main"><strong>{run.scopeName}</strong><small>{new Date(run.finishedAt).toLocaleString()} · {run.outcome === "failed" ? "Needs attention" : total === 0 ? "Already up to date" : `${countLabel(run.uploadedClips + run.downloadedClips, "clip")}, ${countLabel(folders, "folder")}`}</small></span>
      <ChevronDown size={16} className={open ? "is-open" : ""} />
    </button>
    {open && <div className="sync-run-detail">
      <div className="sync-run-counts"><span>{countLabel(run.uploadedClips, "clip")} uploaded</span><span>{countLabel(run.downloadedClips, "clip")} downloaded</span><span>{countLabel(run.uploadedFolders + run.downloadedFolders, "folder")} changed</span></div>
      {run.error && <p className="sync-run-error">{run.error}</p>}
      {items.length > 0 && <ul className="sync-item-list">{items.map(item => <li key={`${item.direction}-${item.entityKind}-${item.entityId}`}><span className="sync-item-direction">{item.direction === "uploaded" ? "↑" : "↓"}</span><span>{item.title}</span><small>{item.entityKind} · {item.direction}</small></li>)}</ul>}
      {loading && <p className="sync-muted">Loading items…</p>}
      {error && <p className="sync-run-error">{error}</p>}
      {items.length < total && !loading && <button type="button" className="sync-load-more" onClick={() => void load(items.length)}>{items.length ? "Show more items" : "Show synced items"}</button>}
    </div>}
  </article>;
}

export function SyncHistoryPanel({ ready, running, refreshKey, onClose, onSync }: { ready: boolean; running: boolean; refreshKey: number; onClose: () => void; onSync: () => void }) {
  const [history, setHistory] = useState<SyncHistory | null>(null);
  const [error, setError] = useState("");
  const [pendingOpen, setPendingOpen] = useState(false);
  const [pendingItems, setPendingItems] = useState<SyncPendingItem[]>([]);
  const [pendingLoading, setPendingLoading] = useState(false);
  const [pendingError, setPendingError] = useState("");
  const pendingTotal = (history?.backlog.clips ?? 0) + (history?.backlog.folders ?? 0);
  async function loadPending() {
    setPendingLoading(true);
    setPendingError("");
    try {
      const next = await syncHistoryPending(pendingItems.length);
      setPendingItems(current => [...current, ...next]);
    } catch (cause) {
      setPendingError(cause instanceof Error ? cause.message : "Could not load waiting items.");
    } finally {
      setPendingLoading(false);
    }
  }
  useEffect(() => {
    let active = true;
    void syncHistory().then(data => { if (active) { setHistory(data); setPendingItems(data.pendingItems); setError(""); } }).catch(cause => { if (active) setError(cause instanceof Error ? cause.message : "Could not load sync history."); });
    return () => { active = false; };
  }, [refreshKey]);
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => { if (event.key === "Escape") onClose(); };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);
  return <section className="sync-history-panel" role="dialog" aria-label="Sync activity">
    <header className="sync-history-header"><div><span className="sync-history-kicker"><Clock3 size={13} /> This device</span><h2>Sync activity</h2><p>What moved to or from your private Google Drive.</p></div><button type="button" className="icon-button" aria-label="Close sync activity" onClick={onClose}><X size={17} /></button></header>
    <div className="sync-history-backlog"><div><span>Waiting to upload</span><strong>{history ? countLabel(history.backlog.clips, "clip") : "…"}</strong><small>{history ? countLabel(history.backlog.folders, "folder") : ""} also waiting</small></div><Folder size={20} /></div>
    {pendingTotal > 0 && <div className="sync-pending"><button type="button" className="sync-pending-toggle" aria-expanded={pendingOpen} onClick={() => setPendingOpen(open => !open)}>{pendingOpen ? "Hide waiting items" : "See what's waiting"}<ChevronDown size={14} className={pendingOpen ? "is-open" : ""} /></button>{pendingOpen && <div className="sync-pending-items"><ul className="sync-item-list">{pendingItems.map(item => <li key={`${item.entityKind}-${item.entityId}`}><span>{item.title}</span><small>{item.entityKind}</small></li>)}</ul>{pendingLoading && <p className="sync-muted">Loading items…</p>}{pendingError && <p className="sync-run-error">{pendingError}</p>}{pendingItems.length < pendingTotal && !pendingLoading && <button type="button" className="sync-load-more" onClick={() => void loadPending()}>Show more waiting items</button>}</div>}</div>}
    <div className="sync-history-action"><button type="button" className="button-primary" disabled={!ready || running} onClick={onSync}><RefreshCw size={15} className={running ? "is-spinning" : ""} />{running ? "Syncing…" : "Sync all now"}</button><span>{ready ? "Local clips remain available offline." : "Connect Google Drive in Settings to start syncing."}</span></div>
    <div className="sync-history-list-heading"><strong>Recent runs</strong><small>Saved locally</small></div>
    {error && <p className="sync-run-error">{error}</p>}
    {!history && !error && <p className="sync-muted">Loading sync activity…</p>}
    {history?.runs.length === 0 && <div className="sync-history-empty"><CloudUpload size={21} /><strong>No sync history yet</strong><span>Your completed and failed runs will appear here.</span></div>}
    <div className="sync-history-runs">{history?.runs.map(run => <RunDetails key={run.id} run={run} />)}</div>
  </section>;
}
