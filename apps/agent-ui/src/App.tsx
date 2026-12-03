import { useEffect, useId, useMemo, useRef, useState } from "react";
import type { CSSProperties, DragEvent, KeyboardEvent, MouseEvent as ReactMouseEvent, PointerEvent as ReactPointerEvent, ReactNode } from "react";
import {
  ArrowRight,
  ArrowDownToLine,
  ArrowLeftRight,
  ArrowUpRight,
  Check,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  ChevronUp,
  Clock3,
  Cloud,
  CloudOff,
  CloudUpload,
  Code2,
  Copy,
  FileText,
  Folder,
  FolderInput,
  Globe,
  Grip,
  HardDrive,
  Heart,
  Image as ImageIcon,
  Inbox,
  Keyboard,
  LayoutGrid,
  List,
  Moon,
	Monitor,
	Minimize2,
	MoreHorizontal,
	PanelBottom,
	PanelTop,
  Palette,
  Pencil,
  Pin,
  Plus,
  Search,
  Square,
  Settings,
  SlidersHorizontal,
  Smile,
  Sun,
  Tag,
	TextCursorInput,
  Trash2,
  X,
} from "lucide-react";
import Lenis from "lenis";
import "lenis/dist/lenis.css";
import type { LucideIcon } from "lucide-react";
import { conversionsForType } from "@snipwise/converters/registry";
import type { ConversionDef } from "@snipwise/converters/registry";
import { exportImage } from "@snipwise/converters/image";
import type { SnipType } from "@snipwise/converters/types";
import { demoSnips, type DemoSnip, typeLabels, typeOrder } from "./demo";
import docsLogo from "simple-icons/icons/googledocs.svg?url";
import sourceLogos from "virtual:source-logos";
import mascotImage from "./assets/snipwise-pal.png";
import { SyncHistoryPanel } from "./SyncHistoryPanel";
import { accountStatus, changeFlag, changeLabel, cleanupHistory, connectDrive, conversionAction, copyImage, copyText, createFolder, dashboardAction, dockAction, dragImageDataURL, driveStatus, hideWindow, isNative, loadInlineShortcuts, loadInlineStatus, loadLibrary, loadSettings, loginAccount, loginGoogle, logoutAccount, moveSnip, newRecoveryPhrase, openConversion, openDashboard, openShelf, registerAccount, renameFolder, renameSnip, restoreSnip, runSync, saveInlineShortcut, saveSettings, pasteSnip, showDragHandle, hideDragHandle, syncStatus, updateStatus, installUpdate, islandAction, trashSnip, type AccountStatus, type DriveStatus, type FolderItem, type InlineShortcut, type InlineStatus, type LocalSettings, type SyncStatus, type UpdateStatus } from "./native";
import { pngDataUrlToBlob } from "./imageData";

type Theme = "light" | "dark";
type ThemeMode = Theme | "system";
type TypeFilter = SnipType | "all";
type PriorityFilter = "all" | "pinned" | "starred";
type Section = "all" | "pinned" | "favorites" | string;
const inFolderPath = (clipFolder: string, folder: string) => clipFolder === folder || clipFolder.startsWith(`${folder} / `);
const renamedFolderPath = (path: string, before: string, after: string) => path === before ? after : path.startsWith(`${before} / `) ? after + path.slice(before.length) : path;
const surfaceMode = new URLSearchParams(window.location.search).get("surface");
const previewTheme = new URLSearchParams(window.location.search).get("theme");
const localOnly = import.meta.env.VITE_SNIPWISE_LOCAL_ONLY === "1";

const typeIcons: Record<SnipType, LucideIcon> = {
  text: FileText,
  code: Code2,
  link: Globe,
  color: Palette,
  image: ImageIcon,
};

function TypeIcon({ type, size = 15 }: { type: SnipType; size?: number }) {
  const Icon = typeIcons[type];
  return <Icon size={size} strokeWidth={1.9} />;
}

function Brand({ compact = false }: { compact?: boolean }) {
  return (
    <div className={`brand ${compact ? "brand-compact" : ""}`}>
      <span className="brand-mark" aria-hidden="true" />
      <span className="brand-name">SnipWise</span>
    </div>
  );
}

function SelectMenu({ label, value, options, onChange, icon: Icon, className = "" }: {
  label: string;
  value: string;
  options: { value: string; label: string; name?: string; depth?: number }[];
  onChange: (value: string) => void;
  icon?: LucideIcon;
  className?: string;
}) {
  const [open, setOpen] = useState(false);
  const [activeIndex, setActiveIndex] = useState(0);
  const rootRef = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const optionRefs = useRef<(HTMLButtonElement | null)[]>([]);
  const listId = useId();
  const selectedIndex = Math.max(0, options.findIndex(option => option.value === value));

  useEffect(() => {
    if (!open) return;
    const onOutside = (event: PointerEvent) => {
      if (!rootRef.current?.contains(event.target as Node)) setOpen(false);
    };
    document.addEventListener("pointerdown", onOutside);
    return () => document.removeEventListener("pointerdown", onOutside);
  }, [open]);

  useEffect(() => {
    if (open) optionRefs.current[activeIndex]?.focus();
  }, [open, activeIndex]);

  function choose(next: string) {
    onChange(next);
    setOpen(false);
    requestAnimationFrame(() => triggerRef.current?.focus());
  }

  function handleKey(event: KeyboardEvent<HTMLDivElement>) {
    if (event.key === "Escape" && open) {
      event.preventDefault();
      setOpen(false);
      triggerRef.current?.focus();
    } else if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault();
      if (!open) {
        setActiveIndex(selectedIndex);
        setOpen(true);
      } else {
        setActiveIndex(index => (index + (event.key === "ArrowDown" ? 1 : -1) + options.length) % options.length);
      }
    } else if ((event.key === "Enter" || event.key === " ") && open) {
      event.preventDefault();
      choose(options[activeIndex].value);
    }
  }

  return <div ref={rootRef} className={`select-menu ${className}`} onKeyDown={handleKey}>
    <button ref={triggerRef} type="button" className="select-trigger" aria-label={label} aria-haspopup="listbox" aria-controls={open ? listId : undefined} aria-expanded={open} onClick={() => { setActiveIndex(selectedIndex); setOpen(current => !current); }}>
      {Icon && <Icon size={16} aria-hidden="true" />}
      <span>{options[selectedIndex]?.label ?? value}</span>
      <ChevronDown size={15} className={open ? "is-open" : ""} aria-hidden="true" />
    </button>
    {open && <div id={listId} className="select-popover" role="listbox" aria-label={label}>
      {options.map((option, index) => <button key={option.value} ref={element => { optionRefs.current[index] = element; }} type="button" role="option" aria-selected={option.value === value} className={`select-option ${option.value === value ? "is-selected" : ""}`} onMouseEnter={() => setActiveIndex(index)} onClick={() => choose(option.value)}><span className="folder-tree-option" style={{ paddingLeft: `${(option.depth ?? 0) * 15}px` }}>{option.depth ? <ChevronRight size={13} /> : null}{option.name ?? option.label}</span>{option.value === value && <Check size={15} />}</button>)}
    </div>}
  </div>;
}

function SourceBadge({ snip }: { snip: DemoSnip }) {
  const logo = ({ Figma: sourceLogos.figma, Chrome: sourceLogos.chrome, "VS Code": sourceLogos["visual-studio-code"], "Google Keep": sourceLogos["google-keep-2020"], "Google Photos": sourceLogos["google-photos"], "Google Docs": docsLogo } as Record<string, string | undefined>)[snip.source];
  return (
    <span className={`source-badge source-${snip.sourceKind}`} title={`Copied from ${snip.source}`}>
      <span className={`source-glyph ${snip.source === "Google Docs" ? "source-glyph-mono" : ""}`} aria-hidden="true">{logo ? <img src={logo} alt="" /> : <FileText size={12} strokeWidth={1.9} />}</span>
      {snip.source}
    </span>
  );
}

function ImageArtwork({ small = false }: { small?: boolean }) {
  return (
    <div className={`image-artwork ${small ? "image-artwork-small" : ""}`} aria-label="Sample image preview" role="img">
      <div className="image-artwork-frame"><ImageIcon size={small ? 28 : 36} strokeWidth={1.2} /><span>Image preview</span></div>
    </div>
  );
}

function SnipVisual({ snip, compact = false }: { snip: DemoSnip; compact?: boolean }) {
  if (snip.type === "color") {
    return (
      <div className="swatch-preview" style={{ backgroundColor: snip.content }}>
        <span>{snip.content}</span>
      </div>
    );
  }
  if (snip.type === "image") return snip.imageUrl ? <img className="captured-image" src={snip.imageUrl} alt={snip.title} draggable={false} /> : <ImageArtwork small={compact} />;
  if (snip.type === "code") {
    return (
      <pre className="code-preview"><span className="code-language">{snip.language}</span>{snip.content}</pre>
    );
  }
  if (snip.type === "link") {
    return (
      <div className="link-preview">
        <span className="link-mark"><Globe size={23} strokeWidth={1.6} /></span>
        <span className="link-domain">{new URL(snip.content).hostname}</span>
        <ArrowUpRight size={16} className="link-arrow" />
      </div>
    );
  }
  return <p className="text-preview">{snip.content}</p>;
}

function DashboardCardPreview({ snip }: { snip: DemoSnip }) {
  if (snip.type === "image") {
    return <div className="dashboard-image-preview"><span className="dashboard-image-mat">{snip.imageUrl ? <img className="dashboard-image-contained" src={snip.imageUrl} alt={snip.title} draggable={false} /> : <ImageIcon size={25} aria-label="Image preview" />}</span></div>;
  }
  if (snip.type === "color") return <div className="dashboard-color-preview"><span className="dashboard-color-swatch" style={{ backgroundColor: snip.content }} /><span>{snip.content.toUpperCase()}</span></div>;
  if (snip.type === "code") return <pre className="dashboard-code-preview">{snip.content}</pre>;
  if (snip.type === "link") {
    const url = new URL(snip.content);
    const route = `${url.pathname}${url.search}${url.hash}`;
    return <div className="dashboard-link-preview"><Globe size={15} /><span>{url.hostname.replace(/^www\./, "")}</span>{route !== "/" && <small title={route}>{route}</small>}<ArrowUpRight size={12} className="dashboard-link-arrow" /></div>;
  }
  return <p className="dashboard-text-preview">{snip.content}</p>;
}

function InlineClipThumb({ snip }: { snip: DemoSnip }) {
  const Icon = typeIcons[snip.type];
  return <span className={`inline-clip-thumb type-${snip.type}`}>
    {snip.type === "image" && snip.imageUrl ? <img src={snip.imageUrl} alt="" /> : snip.type === "color" ? <span className="inline-clip-swatch" style={{ backgroundColor: snip.content }} /> : <Icon size={18} aria-hidden="true" />}
  </span>;
}

function InlineClipPicker({ snips, excluded = [], label, onChoose }: { snips: DemoSnip[]; excluded?: string[]; label: string; onChoose: (id: string) => void }) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const rootRef = useRef<HTMLDivElement>(null);
  const searchRef = useRef<HTMLInputElement>(null);
  const available = useMemo(() => snips.filter(snip => !excluded.includes(snip.id) && `${snip.title} ${snip.content} ${snip.type} ${snip.folder}`.toLowerCase().includes(query.trim().toLowerCase())), [snips, excluded, query]);
  useEffect(() => {
    if (!open) return;
    searchRef.current?.focus();
    const close = (event: PointerEvent) => { if (!rootRef.current?.contains(event.target as Node)) setOpen(false); };
    document.addEventListener("pointerdown", close);
    return () => document.removeEventListener("pointerdown", close);
  }, [open]);
  return <div className="inline-picker" ref={rootRef}>
    <button type="button" className="inline-picker-trigger" aria-expanded={open} onClick={() => { setQuery(""); setOpen(current => !current); }}><Plus size={15} /><span>{label}</span><ChevronDown size={15} className={open ? "is-open" : ""} /></button>
    {open && <div className="inline-picker-panel"><label className="inline-picker-search"><Search size={15} /><input ref={searchRef} value={query} placeholder="Search clips" aria-label="Search clips for inline shortcut" onChange={event => setQuery(event.target.value)} onKeyDown={event => { if (event.key === "Enter") event.preventDefault(); if (event.key === "Escape") { event.stopPropagation(); setOpen(false); } }} /></label><div className="inline-picker-results">
      {available.length ? <>{available.slice(0, 6).map(snip => <button type="button" className="inline-picker-option" key={snip.id} onClick={() => { onChoose(snip.id); setOpen(false); }}><InlineClipThumb snip={snip} /><span className="inline-picker-copy"><strong>{snip.title}</strong><small>{snip.type === "image" ? `${snip.source} · ${snip.age}` : snip.content.replace(/\s+/g, " ")}</small></span><span className={`inline-picker-type type-${snip.type}`}>{typeLabels[snip.type]}</span></button>)}{available.length > 6 && <p className="inline-picker-more">Search to find more clips</p>}</> : <p className="inline-picker-empty">No matching clips</p>}
    </div></div>}
  </div>;
}

interface SnipCardProps {
  snip: DemoSnip;
  selected?: boolean;
  selectionActive?: boolean;
  compact?: boolean;
  onSelect: (event: ReactMouseEvent<HTMLElement> | KeyboardEvent<HTMLElement>) => void;
  onCopy: () => void;
  onPin: () => void;
  onFavorite: () => void;
  onMove: () => void;
  onAddLabel: () => void;
  onNewFolder: () => void;
  onRename: () => void;
  onDelete: () => void;
  onConvert: () => void;
  onInline?: () => void;
  onDrag: (event: DragEvent<HTMLElement>) => void;
  onSync?: () => void;
  /** Previews report hover so the host can start a native copy drag. */
  onPreviewHover?: (element: HTMLElement) => void;
  /** Double-click: paste (dock) or copy (Dashboard). */
  onPick?: () => void;
  /** Dashboard grid cards use the compact ticket-hover layout. */
  layered?: boolean;
}

function SnipCard({ snip, selected = false, selectionActive = false, compact = false, onSelect, onCopy, onPin, onFavorite, onMove, onAddLabel, onNewFolder, onRename, onDelete, onConvert, onInline, onDrag, onSync, onPreviewHover, onPick, layered: layeredGrid = false }: SnipCardProps) {
  const layered = layeredGrid && !compact;
  const [menuOpen, setMenuOpen] = useState(false);
  const menuRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!menuOpen) return;
    const close = (event: PointerEvent) => { if (!menuRef.current?.contains(event.target as Node)) setMenuOpen(false); };
    document.addEventListener("pointerdown", close);
    return () => document.removeEventListener("pointerdown", close);
  }, [menuOpen]);
  return (
    <article
      className={`snip-card type-${snip.type} ${selected ? "is-selected" : ""} ${selectionActive ? "is-selection-active" : ""} ${compact ? "snip-card-compact" : ""} ${layered ? "is-layered" : ""}`}
      tabIndex={0}
      role="button"
      title={selectionActive ? (selected ? "Deselect clip" : "Select clip") : snip.type === "image" ? "Drag image as a PNG file" : "Drag clip into another app"}
      aria-label={`${typeLabels[snip.type]} clip: ${snip.title}${selectionActive ? selected ? ", selected" : ", not selected" : ""}`}
      aria-pressed={selected}
      draggable={!selectionActive}
      onDragStart={selectionActive ? event => event.preventDefault() : onDrag}
      onClick={onSelect}
      onDoubleClick={onPick}
      onKeyDown={(event: KeyboardEvent<HTMLElement>) => {
        if (event.key === "Enter" || event.key === " ") {
          event.preventDefault();
          onSelect(event);
        }
      }}
    >
      {(() => { const actions = <>
        {!compact && <button className="card-convert" type="button" title="Convert clip" onClick={event => { event.stopPropagation(); onConvert(); }}><ArrowLeftRight size={13} /> Convert</button>}
        <button className="card-copy" type="button" title="Copy clip" aria-label={`Copy ${snip.title}`} onClick={event => { event.stopPropagation(); onCopy(); }}><Copy size={13} /> Copy</button>
      </>; const face = <>
      <div className="card-topline">
        <span className="type-tag"><TypeIcon type={snip.type} size={13} />{typeLabels[snip.type]}</span>
        {!layered && !!snip.labels?.length && <div className="card-labels">{snip.labels.slice(0, compact ? 1 : 2).map(label => <span className="card-label" key={label} title={label}><Tag size={11} />{label}</span>)}</div>}
        <div className="card-action-cluster">
          <button className={`card-icon-button card-pin-button ${snip.pinned ? "is-active" : ""}`} type="button" title={snip.pinned ? "Unpin" : "Pin"} aria-label={snip.pinned ? "Unpin" : "Pin"} onClick={event => { event.stopPropagation(); onPin(); }}><Pin size={14} fill={snip.pinned ? "currentColor" : "none"} /></button>
          {<button className={`card-icon-button card-favorite-button ${snip.favorite ? "is-active" : ""}`} type="button" title={snip.favorite ? "Remove favorite" : "Favorite"} aria-label={snip.favorite ? "Remove favorite" : "Favorite"} aria-pressed={!!snip.favorite} onClick={event => { event.stopPropagation(); onFavorite(); }}><Heart size={14} fill={snip.favorite ? "currentColor" : "none"} /></button>}
          {!compact && <div ref={menuRef} className="card-menu-root"><button className="card-icon-button" type="button" title="More clip actions" aria-label={`More actions for ${snip.title}`} aria-expanded={menuOpen} onClick={event => { event.stopPropagation(); setMenuOpen(open => !open); }}><MoreHorizontal size={16} /></button>{menuOpen && <div className="card-action-menu" role="menu" onClick={event => event.stopPropagation()}><button type="button" role="menuitem" onClick={() => { onCopy(); setMenuOpen(false); }}><Copy size={14} />Copy clip</button><button type="button" role="menuitem" onClick={() => { onRename(); setMenuOpen(false); }}><Pencil size={14} />Rename clip</button><button type="button" role="menuitem" onClick={() => { onAddLabel(); setMenuOpen(false); }}><Tag size={14} />Add label</button><button type="button" role="menuitem" onClick={() => { onMove(); setMenuOpen(false); }}><FolderInput size={14} />Move to folder</button><button type="button" role="menuitem" onClick={() => { onNewFolder(); setMenuOpen(false); }}><Plus size={14} />New folder</button>{onInline && <button type="button" role="menuitem" onClick={() => { onInline(); setMenuOpen(false); }}><Keyboard size={14} />Inline shortcut</button>}{onSync && <button type="button" role="menuitem" onClick={() => { onSync(); setMenuOpen(false); }}><CloudUpload size={14} />Sync clip</button>}<button type="button" role="menuitem" className="is-danger" onClick={() => { onDelete(); setMenuOpen(false); }}><Trash2 size={14} />Delete</button></div>}</div>}
        </div>
      </div>
      <div className="card-visual" onPointerEnter={onPreviewHover ? event => onPreviewHover(event.currentTarget) : undefined}>{layered ? <DashboardCardPreview snip={snip} /> : <SnipVisual snip={snip} compact={compact} />}{onPreviewHover && <span className="card-drag-cue" aria-hidden="true"><Plus size={15} strokeWidth={2.5} /></span>}</div>
      <div className="card-bottom">
        <div className="card-heading" onPointerEnter={onPreviewHover ? event => onPreviewHover(event.currentTarget) : undefined}>
          <h3 title={snip.title}>{snip.title}</h3>
        </div>
        {!compact && !layered && <p className="card-description">{snip.type === "text" ? snip.content : snip.type === "code" ? `${snip.language ?? "Code"} snippet, ready to reuse.` : snip.type === "link" ? new URL(snip.content).hostname : snip.type === "color" ? `${snip.content.toUpperCase()} · saved color` : "Image saved to your library."}</p>}
        {layered && !!snip.labels?.length && <div className="card-labels">{snip.labels.slice(0, 2).map(label => <span className="card-label" key={label} title={label}><Tag size={11} />{label}</span>)}</div>}
        {!layered && <span className="card-age">{snip.age}</span>}
        <div className="card-meta">
          {layered ? <><div className="card-origin"><SourceBadge snip={snip} /><span className="card-meta-age">{snip.age}</span><span className="card-meta-folder" title={snip.folder}>{snip.folder}</span></div><div className="card-quick-actions">{actions}</div></> : <><SourceBadge snip={snip} />{actions}</>}
        </div>
      </div>
      </>;
      return layered ? <div className="card-face">{face}</div> : face; })()}
      {selectionActive && <button type="button" className="card-selection-toggle" aria-label={`${selected ? "Deselect" : "Select"} ${snip.title}`} aria-pressed={selected} onClick={event => { event.stopPropagation(); onSelect(event); }} onKeyDown={event => event.stopPropagation()}>{selected ? <Check size={13} strokeWidth={2.5} /> : <Square size={13} strokeWidth={1.8} />}<span>{selected ? "Selected" : "Select"}</span></button>}
    </article>
  );
}

function FilterChips({ value, onChange, counts, includeAll = true }: { value: TypeFilter; onChange: (type: TypeFilter) => void; counts: Record<TypeFilter, number>; includeAll?: boolean }) {
  return (
    <div className="filter-chips" role="group" aria-label="Filter by clip type">
      {includeAll && <button type="button" className={`filter-chip ${value === "all" ? "is-active" : ""}`} onClick={() => onChange("all")}>All <span>{counts.all}</span></button>}
      {typeOrder.map(type => <button key={type} type="button" className={`filter-chip type-${type} ${value === type ? "is-active" : ""}`} onClick={() => onChange(type)}><TypeIcon type={type} size={13} />{typeLabels[type]} <span>{counts[type]}</span></button>)}
    </div>
  );
}

function SelectionMove({ items, onMove }: { items: FolderItem[]; onMove: (folder: string) => void }) {
  return <FolderPicker label="Move to folder" value="" items={items} onChange={onMove} icon={FolderInput} className="selection-move" />;
}

function BulkActionMenu({ count, allFavorite, allPinned, busy, onLabel, onInline, onFavorite, onPin, onDelete }: {
  count: number;
  allFavorite: boolean;
  allPinned: boolean;
  busy: boolean;
  onLabel: () => void;
  onInline: () => void;
  onFavorite: () => void;
  onPin: () => void;
  onDelete: () => void;
}) {
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const close = (event: PointerEvent) => { if (!rootRef.current?.contains(event.target as Node)) setOpen(false); };
    document.addEventListener("pointerdown", close);
    return () => document.removeEventListener("pointerdown", close);
  }, [open]);
  const choose = (action: () => void) => { setOpen(false); action(); };
  return <div ref={rootRef} className="bulk-action-root" onKeyDown={event => { if (event.key === "Escape" && open) { event.stopPropagation(); setOpen(false); } }}>
    <button type="button" className="button-secondary bulk-action-trigger" aria-haspopup="menu" aria-expanded={open} disabled={busy} onClick={() => setOpen(value => !value)}><SlidersHorizontal size={15} /> Actions <ChevronDown size={14} /></button>
    {open && <div className="bulk-action-menu" role="menu" aria-label="Selected clip actions">
      <button type="button" role="menuitem" onClick={() => choose(onLabel)}><Tag size={15} /> Add label</button>
      <button type="button" role="menuitem" disabled={count > 5} title={count > 5 ? "Select at most five clips" : undefined} onClick={() => choose(onInline)}><Keyboard size={15} /> Create inline shortcut{count > 5 ? " (up to 5)" : ""}</button>
      <button type="button" role="menuitem" onClick={() => choose(onFavorite)}><Heart size={15} /> {allFavorite ? "Remove from favorites" : "Add to favorites"}</button>
      <button type="button" role="menuitem" onClick={() => choose(onPin)}><Pin size={15} /> {allPinned ? "Unpin clips" : "Pin clips"}</button>
      <button type="button" role="menuitem" className="is-danger" onClick={() => choose(onDelete)}><Trash2 size={15} /> Delete clips</button>
    </div>}
  </div>;
}

function EmptyState({ title, detail, action }: { title: string; detail: string; action?: ReactNode }) {
  return (
    <div className="empty-state">
      <span className="empty-icon"><Inbox size={26} strokeWidth={1.5} /></span>
      <h3>{title}</h3>
      <p>{detail}</p>
      {action}
    </div>
  );
}

function DetailPanel({ snip, onClose, onCopy, onConvert, onPin, onFavorite, onDelete, folders, folderItems, onMove, onAddLabel, onRemoveLabel, onCreateFolder, onInline, onSync }: { snip: DemoSnip; onClose: () => void; onCopy: () => void; onConvert: () => void; onPin: () => void; onFavorite: () => void; onDelete: () => void; folders: string[]; folderItems: FolderItem[]; onMove: (folder: string) => void; onAddLabel: (label: string) => void; onRemoveLabel: (label: string) => void; onCreateFolder: () => void; onInline?: () => void; onSync?: () => void }) {
  const [draftLabel, setDraftLabel] = useState("");
  return (
    <aside className={`detail-panel type-${snip.type}`} aria-label="Clip details">
      <div className="detail-top"><span>Clip details</span><button type="button" className="icon-button" aria-label="Close details" onClick={onClose}><X size={17} /></button></div>
      <div className="detail-title-row"><span className="detail-type-icon"><TypeIcon type={snip.type} size={18} /></span><span className="detail-title-text"><small>{typeLabels[snip.type]} clip</small><strong>{snip.title}</strong></span></div>
      <div className="detail-preview"><SnipVisual snip={snip} /></div>
      <div className="detail-actions">
        <button type="button" className="button-primary" onClick={onCopy}><Copy size={15} /> Copy clip</button>
        <button type="button" className="button-secondary" onClick={onConvert}><ArrowLeftRight size={15} /> Convert</button>
        {onInline && <button type="button" className="button-secondary" onClick={onInline}><Keyboard size={15} /> Inline shortcut</button>}<button type="button" className="button-text detail-delete" onClick={onDelete}><Trash2 size={15} /> Delete clip</button>
      </div>
      <div className="detail-section"><span className="detail-section-heading">Organize</span><span className="detail-field-label">Folder</span><FolderPicker label="Move clip to folder" value={snip.folder} items={folderItems.filter(item => folders.includes(item.path))} onChange={onMove} className="detail-folder-menu" /><button type="button" className="detail-create-folder" onClick={onCreateFolder}><Plus size={14} /> New folder</button><label className="detail-field-label" htmlFor="clip-label">Labels</label><div className="detail-labels">{snip.labels?.map(label => <span className="detail-label" key={label}><Tag size={11} />{label}<button type="button" aria-label={`Remove ${label} label`} onClick={() => onRemoveLabel(label)}><X size={11} /></button></span>)}</div><form className="label-form" onSubmit={event => { event.preventDefault(); if (draftLabel.trim()) { onAddLabel(draftLabel.trim()); setDraftLabel(""); } }}><input id="clip-label" value={draftLabel} onChange={event => setDraftLabel(event.target.value)} placeholder="Add a label" maxLength={24} /><button type="submit" aria-label="Add label"><Plus size={15} /></button></form></div>
      <div className="detail-section"><span className="detail-section-heading">About this clip</span><dl><div><dt>Source</dt><dd><SourceBadge snip={snip} /></dd></div><div><dt>Saved</dt><dd>{snip.age}</dd></div><div><dt>Category</dt><dd><span className="tiny-type"><TypeIcon type={snip.type} size={12} />{typeLabels[snip.type]}</span></dd></div></dl></div>
      <div className="detail-section"><span className="detail-section-heading">Keep close</span><button type="button" className="detail-list-action" onClick={onPin}><Pin size={15} fill={snip.pinned ? "currentColor" : "none"} />{snip.pinned ? "Unpin this clip" : "Pin this clip"}<ArrowRight size={15} /></button><button type="button" className="detail-list-action" onClick={onFavorite}><Heart size={15} fill={snip.favorite ? "currentColor" : "none"} />{snip.favorite ? "Remove from favorites" : "Add to favorites"}<ArrowRight size={15} /></button>{onSync && <button type="button" className="detail-list-action" onClick={onSync}><CloudUpload size={15} />Sync this clip<ArrowRight size={15} /></button>}</div>
      <div className="detail-footnote">{isNative ? "Stored privately on this device." : "UI preview using sample clips."}</div>
    </aside>
  );
}

function FolderChoices({ folders, items, current, onChoose, className, actionLabel = "Move here" }: { folders: string[]; items: FolderItem[]; current: string; onChoose: (path: string) => void; className: string; actionLabel?: string }) {
  const [parentId, setParentId] = useState("");
  const parent = items.find(item => item.id === parentId);
  const children = items.filter(item => item.parentId === parentId && folders.includes(item.path));
  return <div className={`folder-browser ${className}`}>
    {parent && <div className="folder-browser-heading"><button type="button" className="folder-browser-back" aria-label="Back to parent folders" onClick={() => setParentId(parent.parentId)}><ChevronLeft size={16} /></button><span title={parent.path}>{parent.name}</span></div>}
    {parent ? <button type="button" className={`folder-browser-here ${current === parent.path ? "is-current" : ""}`} onClick={() => onChoose(parent.path)}><FolderInput size={15} /><span>{actionLabel}</span>{current === parent.path && <Check size={14} />}</button> : folders.includes("Unfiled") ? <button type="button" className={`folder-browser-here ${current === "Unfiled" ? "is-current" : ""}`} onClick={() => onChoose("Unfiled")}><Folder size={15} /><span>Unfiled</span>{current === "Unfiled" && <Check size={14} />}</button> : null}
    <div className="folder-browser-rows">{children.map(folder => {
      const hasChildren = items.some(item => item.parentId === folder.id && folders.includes(item.path));
      return <div className="folder-browser-row" key={folder.id}><button type="button" className={`folder-browser-choose ${current === folder.path ? "is-current" : ""}`} title={folder.path} onClick={() => onChoose(folder.path)}><Folder size={15} /><span>{folder.name}</span>{current === folder.path && <Check size={14} />}</button>{hasChildren && <button type="button" className="folder-browser-enter" aria-label={`Open ${folder.name} subfolders`} onClick={() => setParentId(folder.id)}><ChevronRight size={16} /></button>}</div>;
    })}</div>
    {!children.length && parent && <p className="folder-browser-empty">No folders inside yet</p>}
  </div>;
}

function FolderPicker({ label, value, items, onChange, icon: Icon = Folder, className = "", all = false, topLevel = false }: { label: string; value: string; items: FolderItem[]; onChange: (path: string) => void; icon?: LucideIcon; className?: string; all?: boolean; topLevel?: boolean }) {
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);
  useEffect(() => { if (!open) return; const close = (event: PointerEvent) => { if (!rootRef.current?.contains(event.target as Node)) setOpen(false); }; document.addEventListener("pointerdown", close); return () => document.removeEventListener("pointerdown", close); }, [open]);
  const selected = items.find(item => item.path === value);
  return <div className={`select-menu folder-picker ${className}`} ref={rootRef} onKeyDown={event => { if (event.key === "Escape" && open) { event.stopPropagation(); setOpen(false); } }}>
    <button type="button" className="select-trigger" title={selected?.path ?? value} aria-label={label} aria-expanded={open} aria-haspopup="dialog" onClick={() => setOpen(current => !current)}><Icon size={16} /><span>{value === "all" ? "All folders" : value === "Unfiled" ? "Unfiled" : topLevel && !value ? "Top level" : selected?.name ?? label}</span><ChevronDown size={15} className={open ? "is-open" : ""} /></button>
    {open && <div className="folder-picker-popover" role="dialog" aria-label={label}>{all && <button type="button" className={`folder-picker-all ${value === "all" ? "is-current" : ""}`} onClick={() => { onChange("all"); setOpen(false); }}><LayoutGrid size={15} /><span>All folders</span>{value === "all" && <Check size={14} />}</button>}{topLevel && <button type="button" className={`folder-picker-all ${value === "" ? "is-current" : ""}`} onClick={() => { onChange(""); setOpen(false); }}><Folder size={15} /><span>Top level</span>{value === "" && <Check size={14} />}</button>}<FolderChoices className="" folders={[...(topLevel ? [] : ["Unfiled"]), ...items.map(item => item.path)]} items={items} current={value} actionLabel={all ? "Show this folder" : topLevel ? "Create inside here" : "Move here"} onChoose={path => { onChange(path); setOpen(false); }} /></div>}
  </div>;
}

function ConversionModal({ snip, onClose, onCopy, onCopyImage, onComplete }: { snip: DemoSnip; onClose: () => void; onCopy: (value: string) => Promise<boolean>; onCopyImage: (dataUrl: string) => Promise<boolean>; onComplete?: () => void }) {
  const options = conversionsForType(snip.type);
  const [chosen, setChosen] = useState<ConversionDef | null>(null);
  const [result, setResult] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const isQr = chosen?.id === "url.generate-qr" && result.startsWith("data:image/png");
  const isImage = result.startsWith("data:image/");
  const imageExtension = chosen?.id === "image.export-jpg" ? "jpg" : chosen?.id === "image.export-webp" ? "webp" : "png";

  async function run(option: ConversionDef) {
    setChosen(option);
    setBusy(true);
    setError("");
    setResult("");
    try {
      const input = snip.type === "image" ? snip.imageUrl : snip.content;
      if (!input) throw new Error("This clip has no image asset to export.");
      setResult(await option.run(input));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Could not convert this clip.");
    } finally {
      setBusy(false);
    }
  }

  async function copyResult() {
    if (!result || busy) return;
    if (!isImage) {
      if (await onCopy(result)) onComplete?.();
      return;
    }
    try {
      const png = result.startsWith("data:image/png;") ? result : (await exportImage(result, "png")).dataUrl;
      if (await onCopyImage(png)) onComplete?.();
    } catch {
      setError("Could not prepare this image for the Windows clipboard.");
    }
  }

  return (
    <div className="modal-scrim" onMouseDown={onClose}>
      <section className="conversion-modal" role="dialog" aria-modal="true" aria-label="Convert clip" onMouseDown={event => event.stopPropagation()}>
        <header className="conversion-header"><div><span className="eyebrow">Convert clip</span><h2>Make it the format you need.</h2><p>{snip.title}</p></div><button type="button" className="icon-button" aria-label="Close conversion panel" onClick={onClose}><X size={18} /></button></header>
        <div className="conversion-body"><div className="conversion-list"><span className="detail-section-heading">Available formats</span>{options.map(option => <button type="button" key={option.id} className={`conversion-option ${chosen?.id === option.id ? "is-active" : ""}`} onClick={() => void run(option)}><span>{option.label}</span><ArrowRight size={15} /></button>)}</div><div className="conversion-result"><span className="detail-section-heading">{chosen ? chosen.label : "Preview"}</span><div className="conversion-preview-stage">{error ? <p className="conversion-error">{error}</p> : chosen ? isImage ? <div className={`qr-result ${isQr ? "" : "image-result"}`}><img src={result} alt={isQr ? `QR code for ${snip.content}` : `${imageExtension.toUpperCase()} export preview`} />{isQr && <span>{snip.content}</span>}</div> : <pre>{busy ? "Converting…" : result}</pre> : <div className="conversion-placeholder"><ArrowLeftRight size={25} /><p>Choose a conversion to preview it here.</p></div>}</div>{chosen && !error && <div className="conversion-result-actions">{isImage && <button type="button" className="button-secondary" onClick={() => { const link = document.createElement("a"); link.href = result; link.download = `snipwise-${isQr ? "qr" : "image"}.${imageExtension}`; link.click(); onComplete?.(); }}><ArrowDownToLine size={15} /> Download {imageExtension.toUpperCase()}</button>}<button type="button" className="button-primary" disabled={busy || !result} onClick={() => void copyResult()}><Copy size={15} /> {isImage ? "Copy image" : "Copy result"}</button></div>}</div></div>
      </section>
    </div>
  );
}

// Messages from the agent carry an "account: " prefix meant for logs.
function accountMessage(error: unknown, fallback: string): string {
  return (error instanceof Error ? error.message : fallback).replace(/^account:\s*/i, "");
}

function AccountCard() {
  const [status, setStatus] = useState<AccountStatus | null>(null);
  // Google sign-in is the main path: one browser consent, then (only when
  // needed) a recovery-word step that reuses the same consent.
  const [step, setStep] = useState<"start" | "create" | "enter">("start");
  const [showEmail, setShowEmail] = useState(false);
  const [mode, setMode] = useState<"login" | "register">("login");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [phrase, setPhrase] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => {
    if (!isNative) return;
    void accountStatus().then(setStatus).catch(error => setError(accountMessage(error, "Account API unavailable")));
  }, []);
  function finish(next: AccountStatus) {
    setStatus(next); setPassword(""); setPhrase(""); setConfirmed(false); setStep("start");
  }
  async function submit() {
    setBusy(true); setError("");
    try { finish(mode === "register" ? await registerAccount(email, password, phrase) : await loginAccount(email, password, phrase)); }
    catch (error) { setError(accountMessage(error, "Sign-in failed")); }
    finally { setBusy(false); }
  }
  async function submitGoogle(words: string) {
    setBusy(true); setError("");
    try {
      const result = await loginGoogle(words);
      if ("status" in result) { finish(result.status); return; }
      setConfirmed(false);
      if (result.needsRecovery === "create") { setPhrase(await newRecoveryPhrase()); setStep("create"); }
      else { setPhrase(""); setStep("enter"); }
    } catch (error) { setError(accountMessage(error, "Google sign-in failed")); }
    finally { setBusy(false); }
  }
  const signOut = () => { setBusy(true); void logoutAccount().then(() => setStatus({ signedIn: false, deviceReady: false })).catch(error => setError(accountMessage(error, "Sign-out failed"))).finally(() => setBusy(false)); };
  const wordCount = phrase.trim() ? phrase.trim().split(/\s+/).length : 0;
  return <section className="settings-group account-group">
    <div className="settings-group-title"><HardDrive size={18} /><div><h2>SnipWise account</h2><p>Sign in with Google to back up and sync your clips, end-to-end encrypted.</p></div></div>
    {!isNative ? <p className="settings-note">Account sign-in is available in the Windows app.</p>
    : status?.signedIn ? <div className="account-signed-in"><strong>{status.email}</strong><span>{status.deviceReady ? "This device is registered" : "Device setup needed"}</span><button type="button" className="button-secondary" disabled={busy} onClick={signOut}>Sign out</button></div>
    : step === "create" ? <>
      <div className="recovery-phrase"><strong>Last step: save your 24 recovery words</strong><p>Your clips are encrypted with these words. They are the only way to open your clips on another device, and SnipWise cannot reset them.</p><code>{phrase}</code><label><input type="checkbox" checked={confirmed} onChange={event => setConfirmed(event.target.checked)} /> I saved the words somewhere safe.</label></div>
      {error && <p className="account-error" role="alert">{error}</p>}
      <div className="account-actions"><button type="button" className="button-primary" disabled={busy || !confirmed} onClick={() => void submitGoogle(phrase)}>{busy ? "Finishing…" : "Finish sign-in"}</button><button type="button" className="button-text" disabled={busy} onClick={() => { setStep("enter"); setPhrase(""); setError(""); }}>I already have recovery words</button></div>
    </>
    : step === "enter" ? <>
      <p className="settings-note">Signed in with Google. Enter the 24 recovery words for your vault to unlock it on this device.</p>
      <label className="account-phrase-field">Recovery words<textarea rows={3} autoComplete="off" spellCheck={false} value={phrase} onChange={event => setPhrase(event.target.value)} placeholder="word1 word2 word3 …" /></label>
      <p className="settings-note">{wordCount} of 24 words</p>
      {error && <p className="account-error" role="alert">{error}</p>}
      <div className="account-actions"><button type="button" className="button-primary" disabled={busy || wordCount !== 24} onClick={() => void submitGoogle(phrase)}>{busy ? "Unlocking…" : "Unlock and finish"}</button><button type="button" className="button-text" disabled={busy} onClick={() => { setStep("start"); setPhrase(""); setError(""); }}>Cancel</button></div>
    </>
    : <>
      <button type="button" className="button-primary google-signin" disabled={busy} onClick={() => void submitGoogle("")}>{busy ? "Waiting for Google in your browser…" : "Continue with Google"}</button>
      <p className="settings-note">Your browser opens Google once. It signs you in and gives SnipWise its own private Drive folder. SnipWise cannot see your other Drive files.</p>
      {error && <p className="account-error" role="alert">{error}</p>}
      <button type="button" className="button-text" onClick={() => { setShowEmail(open => !open); setError(""); }}>{showEmail ? "Hide email sign-in" : "Use email and password instead"}</button>
      {showEmail && <>
      <div className="settings-segments" role="group" aria-label="Account action"><button type="button" className={mode === "login" ? "is-active" : ""} onClick={() => { setMode("login"); setPhrase(""); setError(""); }}>Sign in</button><button type="button" className={mode === "register" ? "is-active" : ""} onClick={() => { setMode("register"); setPhrase(""); setError(""); }}>Create account</button></div>
      <div className="account-fields"><label>Email<input type="email" autoComplete="email" value={email} onChange={event => setEmail(event.target.value)} /></label><label>Password<input type="password" autoComplete={mode === "register" ? "new-password" : "current-password"} value={password} onChange={event => setPassword(event.target.value)} /></label>
      {mode === "register" ? <>{phrase ? <div className="recovery-phrase"><strong>Write down these 24 words in order</strong><p>They are the only way to decrypt your clips on a new device. SnipWise cannot reset them.</p><code>{phrase}</code><label><input type="checkbox" checked={confirmed} onChange={event => setConfirmed(event.target.checked)} /> I saved the words somewhere safe.</label></div> : <button type="button" className="button-secondary" disabled={busy} onClick={() => { setBusy(true); void newRecoveryPhrase().then(setPhrase).catch(error => setError(accountMessage(error, "Could not create recovery words"))).finally(() => setBusy(false)); }}>Generate recovery words</button>}</> : <label>Recovery words on a new device<textarea rows={3} autoComplete="off" value={phrase} onChange={event => setPhrase(event.target.value)} placeholder="Leave blank if this device already has your recovery words" /></label>}</div>
      <button type="button" className="button-primary" disabled={busy || !email || password.length < 12 || (mode === "register" && !confirmed)} onClick={() => void submit()}>{busy ? "Working…" : mode === "register" ? "Create account and register device" : "Sign in"}</button>
      </>}
    </>}
  </section>;
}

function CloudCard({ settings, saving, onChange, folderIds }: { settings: LocalSettings; saving: boolean; onChange: (changes: Partial<LocalSettings>) => void; folderIds: Map<string, string> }) {
  const [drive, setDrive] = useState<DriveStatus | null>(null);
  const [account, setAccount] = useState<AccountStatus | null>(null);
  const [folder, setFolder] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  useEffect(() => {
    if (!isNative) return;
    const refresh = () => { void Promise.all([accountStatus(), driveStatus()]).then(([a, d]) => { setAccount(a); setDrive(d); }).catch(() => {}); };
    refresh(); const timer = window.setInterval(refresh, 5000); return () => window.clearInterval(timer);
  }, []);
  async function syncNow(selectedFolder = "") {
    setBusy(true); setMessage("");
	try { const result = await runSync({ folderId: selectedFolder }); setMessage(`Synced ${result.uploadedClips} clips up, ${result.downloadedClips} down, and ${result.uploadedFolders + result.downloadedFolders} folder changes.`); }
    catch (error) { setMessage(error instanceof Error ? error.message : "Sync failed"); }
    finally { setBusy(false); }
  }
  return <section className="settings-group cloud-group"><div className="settings-group-title"><HardDrive size={18} /><div><h2>Google Drive sync</h2><p>Encrypted clips move directly between this device and your private Drive app data.</p></div></div>
    <p className="settings-note">{!isNative ? "Available in the Windows app." : !account?.signedIn ? "Open Account in Settings to sign in, then connect Drive here." : !drive?.configured ? "Google connection is unavailable. Restart from Start-SnipWise-Test.cmd." : drive.connected ? "Google Drive connected." : "Connect the Google account with your SnipWise email. The browser will ask for private Drive app data access."}</p>
    {account?.signedIn && drive?.configured && !drive.connected && <button type="button" className="button-primary" disabled={busy} onClick={() => { setBusy(true); setMessage(""); void connectDrive().then(() => driveStatus().then(setDrive)).catch(error => setMessage(String(error))).finally(() => setBusy(false)); }}>{busy ? "Waiting for Google…" : "Connect Google Drive"}</button>}
    {account?.signedIn && drive?.connected && <><div className="settings-segments sync-mode" role="group" aria-label="Sync mode"><button type="button" className={settings.syncMode === "manual" ? "is-active" : ""} aria-pressed={settings.syncMode === "manual"} disabled={saving} onClick={() => onChange({ syncMode: "manual" })}>On click</button><button type="button" className={settings.syncMode === "automatic" ? "is-active" : ""} aria-pressed={settings.syncMode === "automatic"} disabled={saving} onClick={() => onChange({ syncMode: "automatic" })}>Automatic</button></div><p className="settings-note">Automatic sync checks in the background about every 90 seconds. Capture and the quick dock stay offline.</p><div className="cloud-actions"><button type="button" className="button-primary" disabled={busy} onClick={() => void syncNow()}>Sync all clips now</button><select aria-label="Folder to sync" value={folder} onChange={event => setFolder(event.target.value)}><option value="">Choose a folder</option>{[...folderIds.entries()].map(([name, id]) => <option key={id} value={id}>{name}</option>)}</select><button type="button" className="button-secondary" disabled={busy || !folder} onClick={() => void syncNow(folder)}>Sync whole folder</button></div></>}
    {message && <p className="settings-note" role="status">{message}</p>}
  </section>;
}

function SettingsPage({ settings, saving, onChange, onCleanup, folderIds, snips, inlineShortcuts, onEditInline, onRemoveInline }: { settings: LocalSettings; saving: boolean; onChange: (changes: Partial<LocalSettings>) => void; onCleanup: () => void; folderIds: Map<string, string>; snips: DemoSnip[]; inlineShortcuts: InlineShortcut[]; onEditInline: (id: string) => void; onRemoveInline: (id: string) => void }) {
  const [recording, setRecording] = useState(false);
	const [recordHint, setRecordHint] = useState("");
	const [page, setPage] = useState<"account" | "sync" | "appearance" | "shortcuts" | "inline" | "cleanup" | "pal" | "startup">(localOnly ? "appearance" : "account");
	const [inlineStatus, setInlineStatus] = useState<InlineStatus | null>(null);
	useEffect(() => {
		if (page !== "inline" || !isNative) return;
		let active = true;
		const refresh = () => void loadInlineStatus().then(status => { if (active) setInlineStatus(status); }).catch(() => { if (active) setInlineStatus(null); });
		refresh();
		const timer = window.setInterval(refresh, 1500);
		return () => { active = false; window.clearInterval(timer); };
	}, [page]);
	const inlineReason: Record<string, string> = { waiting: "Waiting for ;name then Space", checking: "Checking the focused field", verification_timed_out: "The editor took too long to verify; shortcut skipped", focus_unavailable: "Windows did not report a focused control", input_changed: "Typing continued before expansion", field_not_verified: "This app did not expose a safe editable field", secure_desktop: "Windows is using a protected desktop", app_unavailable: "Windows could not identify the app", app_excluded: "Shortcuts are excluded in this app", password_field: "Protected field: shortcut skipped", accessibility_unavailable: "Windows accessibility is unavailable", focused_field_unavailable: "Windows could not identify the focused field", password_check_unavailable: "Windows could not verify that this is not a password field", enabled_check_unavailable: "Windows could not verify that this field is enabled", field_disabled: "The focused field is disabled", focus_not_verified: "Windows could not confirm keyboard focus in this editor", focus_property_unavailable: "This app did not provide its focused-element status", focused_element_flag_missing: "Windows could not confirm focus in an editable field", editor_focusability_unavailable: "This app did not provide editor focusability", editor_parent_not_focusable: "The editor container reported that it cannot take focus", control_type_unavailable: "Windows could not identify the focused control type", editor_role_missing: "Windows could not verify a writable text field", shortcut_not_found: "No saved shortcut matched", focus_changed: "Focus changed before expansion", image_unavailable: "Image could not be restored", clip_unavailable: "Clip content is unavailable", send_failed: "The app did not accept injected input", sent: "Expansion sent to the app" };
	const [inlineReasonCode = "waiting", inlineReasonDetail] = inlineStatus?.reason?.split("|", 2) ?? [];
	const inlineReasonText = `${inlineReason[inlineReasonCode] ?? "Ready"}${inlineReasonDetail ? ` [${inlineReasonDetail}]` : ""}`;
	const allPages = [
		{ id: "account", label: "Account", icon: HardDrive, group: "Your account", detail: "Sign in and protect your private library." },
		{ id: "sync", label: "Google Drive sync", icon: Cloud, group: "Your account", detail: "Choose when encrypted clips move between your devices." },
		{ id: "appearance", label: "Appearance", icon: Palette, group: "Preferences", detail: "Set the look of the dock and Dashboard." },
		{ id: "shortcuts", label: "Quick dock", icon: Keyboard, group: "Preferences", detail: "Keep your clipboard a shortcut away." },
		{ id: "inline", label: "Inline shortcuts", icon: TextCursorInput, group: "Preferences", detail: "Type a short name to insert saved clips in other apps." },
		{ id: "cleanup", label: "History cleanup", icon: Clock3, group: "Preferences", detail: "Choose how long ordinary clips stay on this device." },
		{ id: "pal", label: "Pixel pal", icon: Heart, group: "Preferences", detail: "Control your screen companion and capture sound." },
		{ id: "startup", label: "Background", icon: Monitor, group: "Preferences", detail: "Keep SnipWise ready when the windows are closed." },
	] as const;
	const pages = localOnly ? allPages.filter(item => item.id !== "account" && item.id !== "sync") : allPages;
	const activePage = pages.find(item => item.id === page) ?? pages[0];
  useEffect(() => {
    if (!recording) return;
    const capture = (event: globalThis.KeyboardEvent) => {
      event.preventDefault();
      event.stopImmediatePropagation();
      if (event.key === "Escape") { setRecording(false); setRecordHint("Recording cancelled"); return; }
      if (["Control", "Alt", "Shift", "Meta"].includes(event.key)) return;
      const key = /^Key[A-Z]$/.test(event.code) ? event.code.slice(3) : event.key.toUpperCase();
      const parts = [event.ctrlKey && "Ctrl", event.altKey && "Alt", event.shiftKey && "Shift", event.metaKey && "Win"].filter(Boolean);
      if (!/^[A-Z]$/.test(key) || (!event.metaKey && parts.length < 2)) {
        setRecordHint("Use a letter with Win, or with two of Ctrl, Alt and Shift.");
        return;
      }
      setRecording(false);
      setRecordHint("");
      onChange({ shortcut: [...parts, key].join("+") });
    };
    const cancel = () => { setRecording(false); setRecordHint("Recording stopped when SnipWise lost focus."); };
    window.addEventListener("keydown", capture, true);
    window.addEventListener("blur", cancel);
    return () => { window.removeEventListener("keydown", capture, true); window.removeEventListener("blur", cancel); };
  }, [recording, onChange]);
  const retentionOptions: { value: LocalSettings["retention"]; title: string; detail: string }[] = [
    { value: "never", title: "Never", detail: "Recommended · Keep your history until you delete it." },
    { value: "1y", title: "1 year", detail: "Remove ordinary clips after one year." },
    { value: "6m", title: "6 months", detail: "Remove ordinary clips after six months." },
    { value: "1m", title: "1 month", detail: "Remove ordinary clips after one month." },
  ];
  return <div className="settings-page">
    <div className="page-heading settings-heading"><div><h1>Settings</h1><p>{localOnly ? "Your clips, shortcuts, and preferences stay on this device." : "Make SnipWise work the way you do."}</p></div></div>
	<div className="settings-layout">
		<nav className="settings-nav" aria-label="Settings sections">
			{pages.map((item, index) => <div key={item.id}>{(index === 0 || pages[index - 1].group !== item.group) && <span className="settings-nav-label">{item.group}</span>}<button type="button" className={`settings-nav-item ${page === item.id ? "is-active" : ""}`} aria-current={page === item.id ? "page" : undefined} onClick={() => setPage(item.id)}><item.icon size={16} />{item.label}</button></div>)}
		</nav>
		<div className="settings-content"><div className="settings-content-heading"><span>{activePage.group}</span><h2>{activePage.label}</h2><p>{activePage.detail}</p></div>
    <div className="settings-grid">
      {!localOnly && page === "account" && <AccountCard />}
      {!localOnly && page === "sync" && <CloudCard settings={settings} saving={saving} onChange={onChange} folderIds={folderIds} />}
      {page === "appearance" && <section className="settings-group"><div className="settings-group-title"><Palette size={18} /><div><h2>Appearance</h2><p>Use the same theme in the dock, Dashboard, and converter.</p></div></div><div className="settings-segments" role="group" aria-label="Color theme">
        {([ ["light", Sun, "Light"], ["dark", Moon, "Dark"], ["system", Monitor, "System"] ] as const).map(([value, Icon, label]) => <button key={value} type="button" className={settings.theme === value ? "is-active" : ""} aria-pressed={settings.theme === value} disabled={saving} onClick={() => onChange({ theme: value })}><Icon size={17} />{label}</button>)}
      </div></section>}
      {page === "shortcuts" && <section className="settings-group"><div className="settings-group-title"><Keyboard size={18} /><div><h2>Tray shortcut</h2><p>Choose a chord that works across your apps.</p></div></div><div className="settings-field-row"><SelectMenu label="Tray shortcut" value={settings.shortcut} options={[{ value: "auto", label: "Auto · Ctrl+Shift+V, then Win+V" }, { value: "Ctrl+Shift+V", label: "Ctrl+Shift+V" }, { value: "Ctrl+Alt+V", label: "Ctrl+Alt+V" }, { value: "Alt+Shift+V", label: "Alt+Shift+V" }, ...(settings.shortcut !== "auto" && !["Ctrl+Shift+V", "Ctrl+Alt+V", "Alt+Shift+V"].includes(settings.shortcut) ? [{ value: settings.shortcut, label: settings.shortcut }] : [])]} onChange={shortcut => onChange({ shortcut })} icon={Keyboard} className="settings-shortcut-select" /><button type="button" className={`shortcut-recorder button-secondary ${recording ? "is-recording" : ""}`} aria-pressed={recording} disabled={saving} onClick={event => { event.currentTarget.focus(); setRecordHint(""); setRecording(true); }}>{recording ? "Press shortcut · Esc cancels" : "Record shortcut"}</button></div>{recordHint && <p className="settings-note" role="status">{recordHint}</p>}<label className="settings-toggle-row"><span><strong>Paste after picking</strong><small>Enter or a double-click in the dock pastes the clip into the app you were using, like Win+V. Images included.</small></span><input type="checkbox" checked={settings.pasteOnPick} disabled={saving} onChange={event => onChange({ pasteOnPick: event.target.checked })} /><span className="settings-switch" aria-hidden="true" /></label><p className="settings-note">Active now: <strong>{settings.activeShortcut}</strong>. If Windows or another app owns your choice, your current shortcut stays active.</p></section>}
      {page === "inline" && <section className="settings-group inline-settings-group">
        <div className="settings-group-title"><Keyboard size={18} /><div><h2>Inline shortcuts</h2><p>Insert saved clips by typing ;name and Space.</p></div></div>
        <label className="settings-toggle-row"><span><strong>Use inline shortcuts</strong><small>Works in supported editable fields. Password and unknown fields are skipped.</small></span><input type="checkbox" checked={settings.inlineEnabled} disabled={saving} onChange={event => onChange({ inlineEnabled: event.target.checked })} /><span className="settings-switch" aria-hidden="true" /></label>
		{isNative && <p className="settings-note inline-status" role="status">Shortcut check: {inlineStatus?.state === "on" ? `${inlineReasonText} · ${inlineStatus.attempts} matches, ${inlineStatus.expanded} sent` : "Off"}. The check never stores what you type.</p>}
        <div className="inline-settings-heading"><strong>Saved shortcuts</strong><span>{inlineShortcuts.length}</span></div>
        {inlineShortcuts.length ? <div className="inline-shortcut-list">{inlineShortcuts.map(shortcut => { const clips = (shortcut.snipIds?.length ? shortcut.snipIds : [shortcut.snipId]).map(id => snips.find(snip => snip.id === id)); return <div className="inline-shortcut-entry" key={shortcut.snipId}><span className="inline-shortcut-alias">;{shortcut.alias}</span><span className="inline-shortcut-thumbs">{clips.slice(0, 3).map((clip, index) => clip ? <InlineClipThumb snip={clip} key={clip.id} /> : <span className="inline-clip-thumb" key={index}><FileText size={15} /></span>)}</span><span className="inline-shortcut-summary"><strong>{clips.length === 1 ? clips[0]?.title ?? "Saved clip" : `${clips.length} clips in order`}</strong><small>{clips.map(clip => clip?.title ?? "Saved clip").join(" · ")}</small></span><button type="button" className="button-text" onClick={() => onEditInline(shortcut.snipId)}>Edit</button><button type="button" className="button-text" onClick={() => onRemoveInline(shortcut.snipId)} aria-label={`Remove ;${shortcut.alias}`}><Trash2 size={14} /></button></div>; })}</div> : <p className="settings-note">No inline shortcuts yet. Choose a clip below or use a clip’s More menu.</p>}
        <div className="inline-settings-create"><InlineClipPicker snips={snips} label="Choose a clip for a new shortcut" onChoose={onEditInline} /></div>
        <label className="detail-field-label" htmlFor="inline-excluded-apps">Excluded apps</label><input id="inline-excluded-apps" className="settings-inline-exclusions" defaultValue={settings.inlineExcludedApps} placeholder="e.g. discord.exe, slack.exe" onBlur={event => { const value = event.target.value.trim(); if (value !== settings.inlineExcludedApps) onChange({ inlineExcludedApps: value }); }} onKeyDown={event => { if (event.key === "Enter") event.currentTarget.blur(); }} />
        <p className="settings-note">Separate app executable names with commas. Images paste one at a time. Some editors do not expose a verifiable text field; use the quick dock there. Shortcuts stay on this device while clip content syncs separately.</p>
      </section>}
      {page === "cleanup" && <section className="settings-group"><div className="settings-group-title"><Clock3 size={18} /><div><h2>History cleanup</h2><p>Only ordinary clips expire. Pinned and favorite clips stay until you delete them.</p></div></div><div className="settings-retention" role="radiogroup" aria-label="History cleanup period">{retentionOptions.map(option => <button key={option.value} type="button" role="radio" aria-checked={settings.retention === option.value} className={settings.retention === option.value ? "is-active" : ""} disabled={saving} onClick={() => onChange({ retention: option.value })}><span className="settings-radio" /><span><strong>{option.title}</strong><small>{option.detail}</small></span></button>)}</div><div className="settings-cleanup-foot"><span>Cleanup runs when you choose a period, at launch, and each day.</span><button type="button" className="button-secondary" disabled={settings.retention === "never" || saving} onClick={onCleanup}>Clean up now</button></div></section>}
      {page === "pal" && <section className="settings-group"><div className="settings-group-title"><img className="settings-pal" src={mascotImage} alt="" /><div><h2>Pixel pal</h2><p>Your screen companion reacts when SnipWise saves clips.</p></div></div><label className="settings-toggle-row"><span><strong>Show pixel pal</strong><small>Drag it to any screen corner. Top corners hang; bottom corners sit.</small></span><input type="checkbox" checked={settings.mascotEnabled} disabled={saving} onChange={event => onChange({ mascotEnabled: event.target.checked })} /><span className="settings-switch" aria-hidden="true" /></label><label className="settings-toggle-row"><span><strong>Capture sound</strong><small>A soft chime when the pal reports a saved clip.</small></span><input type="checkbox" checked={settings.soundEnabled} disabled={saving} onChange={event => onChange({ soundEnabled: event.target.checked })} /><span className="settings-switch" aria-hidden="true" /></label></section>}
      {page === "startup" && <section className="settings-group"><div className="settings-group-title"><HardDrive size={18} /><div><h2>Run in background</h2><p>Keep capture and copy notifications ready after you close the windows.</p></div></div><label className="settings-toggle-row"><span><strong>Start when I sign in</strong><small>Starts quietly in your Windows tray. Quit SnipWise from the tray to stop it.</small></span><input type="checkbox" checked={settings.startAtLogin} disabled={saving} onChange={event => onChange({ startAtLogin: event.target.checked })} /><span className="settings-switch" aria-hidden="true" /></label></section>}
    </div>
		</div>
	</div>
  </div>;
}

function useCounts(snips: DemoSnip[]): Record<TypeFilter, number> {
  return useMemo(() => ({ all: snips.length, text: snips.filter(s => s.type === "text").length, code: snips.filter(s => s.type === "code").length, link: snips.filter(s => s.type === "link").length, color: snips.filter(s => s.type === "color").length, image: snips.filter(s => s.type === "image").length }), [snips]);
}

export function App() {
  const [themeMode, setThemeMode] = useState<ThemeMode>(() => previewTheme === "dark" || previewTheme === "light" ? previewTheme : (localStorage.getItem("snipwise-theme-mode") as ThemeMode) || "system");
  const [systemDark, setSystemDark] = useState(() => window.matchMedia("(prefers-color-scheme: dark)").matches);
  const theme: Theme = themeMode === "system" ? (systemDark ? "dark" : "light") : themeMode;
  const [settings, setSettings] = useState<LocalSettings>({ theme: themeMode, shortcut: "auto", retention: "never", startAtLogin: true, mascotEnabled: true, mascotCorner: "bottom-right", syncMode: "manual", soundEnabled: true, pasteOnPick: true, inlineEnabled: true, inlineExcludedApps: "", activeShortcut: window.__SNIPWISE__?.shortcut ?? "Ctrl+Shift+V" });
  const [settingsOpen, setSettingsOpen] = useState(() => new URLSearchParams(window.location.search).get("view") === "settings");
  const [settingsSaving, setSettingsSaving] = useState(false);
  const [snips, setSnips] = useState(isNative ? [] : demoSnips);
  const islandSurface = surfaceMode === "island";
  const nativeSurface = islandSurface ? "shelf" : surfaceMode;
  const [shelfOpen, setShelfOpen] = useState(surfaceMode !== "dashboard" && surfaceMode !== "library" && surfaceMode !== "conversion");
  const [shelfQuery, setShelfQuery] = useState("");
  const [libraryQuery, setLibraryQuery] = useState("");
  const [shelfType, setShelfType] = useState<TypeFilter>("all");
  const [shelfPriority, setShelfPriority] = useState<PriorityFilter>("all");
  const [shelfFolder, setShelfFolder] = useState("all");
  const [dockEdge, setDockEdge] = useState<"top" | "bottom" | "free">("top");
  const [libraryType, setLibraryType] = useState<TypeFilter>("all");
  const [section, setSection] = useState<Section>("all");
  const [selectedId, setSelectedId] = useState<string | null>(null);
	const [selectedIds, setSelectedIds] = useState<Set<string>>(new Set()); // Dashboard bulk actions only.
  const [selectionMode, setSelectionMode] = useState(false);
  const [bulkLabelOpen, setBulkLabelOpen] = useState(false);
  const [bulkLabelDraft, setBulkLabelDraft] = useState("");
  const [bulkDeleteOpen, setBulkDeleteOpen] = useState(false);
  const [bulkBusy, setBulkBusy] = useState(false);
  const [inlineFromSelection, setInlineFromSelection] = useState(false);
  const [sidebarWidth, setSidebarWidth] = useState(() => Math.max(216, Math.min(340, Number(localStorage.getItem("snipwise-sidebar-width")) || 254)));
  const [view, setView] = useState<"grid" | "list">("grid");
  const [sourceFilter, setSourceFilter] = useState("all");
  const [libraryFolder, setLibraryFolder] = useState("all");
  const [dropFolder, setDropFolder] = useState<string | null>(null);
  const [folders, setFolders] = useState(isNative ? ["Unfiled"] : ["Ideas", "Brand assets", "Work", "Reading list"]);
  const [folderIds, setFolderIds] = useState(new Map<string, string>());
  const [folderItems, setFolderItems] = useState<FolderItem[]>(isNative ? [] : ["Ideas", "Brand assets", "Work", "Reading list"].map(name => ({ id: name, name, parentId: "", path: name, depth: 0 })));
  const [creatingFolder, setCreatingFolder] = useState(false);
  const [newFolder, setNewFolder] = useState("");
  const [newFolderParent, setNewFolderParent] = useState("");
	const [renameFolderTarget, setRenameFolderTarget] = useState<FolderItem | null>(null);
	const [renameFolderDraft, setRenameFolderDraft] = useState("");
  const [collapsedFolders, setCollapsedFolders] = useState<Set<string>>(new Set());
  const [conversionOpen, setConversionOpen] = useState(false);
  const [requestedConversionId, setRequestedConversionId] = useState<string | null>(() => new URLSearchParams(window.location.search).get("convert"));
  const [deleteTargetId, setDeleteTargetId] = useState<string | null>(null);
  const [moveTargetId, setMoveTargetId] = useState<string | null>(null);
  const [labelTargetId, setLabelTargetId] = useState<string | null>(null);
  const [labelDraft, setLabelDraft] = useState("");
  const [renameTargetId, setRenameTargetId] = useState<string | null>(null);
  const [renameDraft, setRenameDraft] = useState("");
  const [folderForSnipId, setFolderForSnipId] = useState<string | null>(null);
  const [inlineTargetId, setInlineTargetId] = useState<string | null>(null);
  const [inlineDraft, setInlineDraft] = useState("");
  const [inlineIDsDraft, setInlineIDsDraft] = useState<string[]>([]);
  const [inlineShortcuts, setInlineShortcuts] = useState<InlineShortcut[]>([]);
  const [inlineSaving, setInlineSaving] = useState(false);
  useEffect(() => {
    if (!islandSurface || !isNative) return;
    const expanded = conversionOpen || creatingFolder || Boolean(renameFolderTarget || deleteTargetId || moveTargetId || labelTargetId || renameTargetId || inlineTargetId);
    void islandAction(expanded ? "preview" : "compact");
  }, [islandSurface, conversionOpen, creatingFolder, renameFolderTarget, deleteTargetId, moveTargetId, labelTargetId, renameTargetId, inlineTargetId]);

  const [sortOrder, setSortOrder] = useState<"newest" | "oldest" | "title">("newest");
  const [toast, setToast] = useState("");
	const [readyUpdate, setReadyUpdate] = useState<UpdateStatus | null>(null);
	const [deferredUpdate, setDeferredUpdate] = useState(() => localStorage.getItem("snipwise-deferred-update") ?? "");
	const [installingUpdate, setInstallingUpdate] = useState(false);
	const [toastTone, setToastTone] = useState<"default" | "sync" | "error">("default");
	const [dockMenuOpen, setDockMenuOpen] = useState(false);
  const dockMoreRef = useRef<HTMLButtonElement>(null);
  const dockMenuRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!dockMenuOpen) return;
    const closeOnOutside = (event: PointerEvent) => {
      const target = event.target as Node;
      if (!dockMoreRef.current?.contains(target) && !dockMenuRef.current?.contains(target)) setDockMenuOpen(false);
    };
    const closeOnEscape = (event: globalThis.KeyboardEvent) => { if (event.key === "Escape") setDockMenuOpen(false); };
    document.addEventListener("pointerdown", closeOnOutside);
    document.addEventListener("keydown", closeOnEscape);
    return () => { document.removeEventListener("pointerdown", closeOnOutside); document.removeEventListener("keydown", closeOnEscape); };
  }, [dockMenuOpen]);
	const dockDragging = useRef(false);
	const dockMovePending = useRef(false);
  const shelfSearchRef = useRef<HTMLInputElement>(null);
  const librarySearchRef = useRef<HTMLInputElement>(null);
  const toastTimer = useRef<number | undefined>(undefined);
  const scrollWrapperRef = useRef<HTMLElement>(null);
  const scrollContentRef = useRef<HTMLDivElement>(null);

  const [syncInfo, setSyncInfo] = useState<{ ready: boolean; signedIn: boolean; status: SyncStatus | null }>({ ready: false, signedIn: false, status: null });
  const [syncBusy, setSyncBusy] = useState(false);
	const [syncHistoryOpen, setSyncHistoryOpen] = useState(false);
	const [syncHistoryVersion, setSyncHistoryVersion] = useState(0);
  const shelfCountSource = useMemo(() => snips.filter(s =>
    (shelfFolder === "all" || inFolderPath(s.folder, shelfFolder)) &&
    (shelfPriority === "all" || (shelfPriority === "pinned" ? s.pinned : s.favorite)) &&
    matchesQuery(s, shelfQuery)
  ), [snips, shelfFolder, shelfPriority, shelfQuery]);
  const libraryCountSource = useMemo(() => snips.filter(s =>
    (section === "all" || (section === "pinned" && s.pinned) || (section === "favorites" && s.favorite) || inFolderPath(s.folder, section)) &&
    (libraryFolder === "all" || inFolderPath(s.folder, libraryFolder)) &&
    (sourceFilter === "all" || s.source === sourceFilter) && matchesQuery(s, libraryQuery)
  ), [snips, section, libraryFolder, sourceFilter, libraryQuery]);
  const shelfCounts = useCounts(shelfCountSource);
  const libraryCounts = useCounts(libraryCountSource);
  const selected = snips.find(s => s.id === selectedId);
  const deleteTarget = snips.find(s => s.id === deleteTargetId);
  const moveTarget = snips.find(s => s.id === moveTargetId);
  const labelTarget = snips.find(s => s.id === labelTargetId);
  const renameTarget = snips.find(s => s.id === renameTargetId);
  const inlineTarget = snips.find(s => s.id === inlineTargetId);
  const sources = useMemo(() => Array.from(new Set(snips.map(s => s.source))), [snips]);
  const shelfSnips = useMemo(() => shelfCountSource.filter(s => shelfType === "all" || s.type === shelfType)
    .sort((a, b) => Number(b.pinned) - Number(a.pinned) || (b.createdAtMs ?? 0) - (a.createdAtMs ?? 0)), [shelfCountSource, shelfType]);
  const activeShelfSnip = shelfSnips.find(s => s.id === selectedId) ?? shelfSnips[0];
  const conversionTarget = conversionOpen && selected ? selected : shelfOpen ? activeShelfSnip : selected;
  const librarySnips = useMemo(() => libraryCountSource.filter(s => libraryType === "all" || s.type === libraryType)
    .sort((a, b) => Number(b.pinned) - Number(a.pinned) || (sortOrder === "title" ? a.title.localeCompare(b.title) : (sortOrder === "oldest" ? 1 : -1) * ((a.createdAtMs ?? 0) - (b.createdAtMs ?? 0)))), [libraryCountSource, libraryType, sortOrder]);
  const selectedSnips = librarySnips.filter(snip => selectedIds.has(snip.id));
  useEffect(() => { setSelectedIds(new Set()); setSelectionMode(false); }, [section, libraryType, libraryFolder, sourceFilter, libraryQuery]);
  useEffect(() => { if (isNative && selectionMode) hideDragHandle(); }, [selectionMode]);

  useEffect(() => {
    if (!isNative) return;
    let mounted = true;
    const refresh = async () => {
      try {
        const snapshot = await loadLibrary();
        if (!mounted) return;
        setSnips(snapshot.snips);
        setFolders(snapshot.folders);
        setFolderIds(snapshot.folderIds);
        setFolderItems(snapshot.folderItems);
      } catch (error) {
        if (mounted) showToast(error instanceof Error ? error.message : "Could not load local clips");
      }
    };
    void refresh();
    window.addEventListener("snipwise-captured", refresh);
    const timer = window.setInterval(() => void refresh(), 1800);
    return () => { mounted = false; window.removeEventListener("snipwise-captured", refresh); window.clearInterval(timer); };
  }, []);

  useEffect(() => {
    if (!isNative || !settingsOpen) return;
    let live = true;
    void loadInlineShortcuts().then(items => { if (live) setInlineShortcuts(items); }).catch(() => {});
    return () => { live = false; };
  }, [settingsOpen]);

  useEffect(() => {
    if (!requestedConversionId || (nativeSurface !== "dashboard" && nativeSurface !== "shelf")) return;
    if (!snips.some(snip => snip.id === requestedConversionId)) return;
    setSelectedId(requestedConversionId);
    setConversionOpen(true);
    setRequestedConversionId(null);
  }, [requestedConversionId, snips, nativeSurface]);

  useEffect(() => {
    const open = (event: Event) => setRequestedConversionId((event as CustomEvent<string>).detail);
    const close = () => setConversionOpen(false);
    window.addEventListener("snipwise-open-conversion", open);
    window.addEventListener("snipwise-close-conversion", close);
    return () => { window.removeEventListener("snipwise-open-conversion", open); window.removeEventListener("snipwise-close-conversion", close); };
  }, []);

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
  }, [theme]);

  useEffect(() => {
    localStorage.setItem("snipwise-theme-mode", themeMode);
  }, [themeMode]);

  useEffect(() => {
    const media = window.matchMedia("(prefers-color-scheme: dark)");
    const update = () => setSystemDark(media.matches);
    media.addEventListener("change", update);
    return () => media.removeEventListener("change", update);
  }, []);

  useEffect(() => {
    if (!isNative) return;
    let live = true;
    const refresh = async () => {
      try {
        const next = await loadSettings();
        if (live) {
          setSettings(next);
          setThemeMode(next.theme);
          if (window.__SNIPWISE__) window.__SNIPWISE__.shortcut = next.activeShortcut;
        }
      } catch { /* Keep the last local preference until the agent responds. */ }
    };
    void refresh();
    const timer = window.setInterval(() => void refresh(), 10000);
    window.addEventListener("focus", refresh);
    return () => { live = false; window.clearInterval(timer); window.removeEventListener("focus", refresh); };
  }, []);

  useEffect(() => {
    if (!isNative) return;
    const refresh = () => { void loadSettings().then(setSettings).catch(() => undefined); };
    window.addEventListener("snipwise-settings-changed", refresh);
    return () => window.removeEventListener("snipwise-settings-changed", refresh);
  }, []);

  useEffect(() => {
    if (!isNative || nativeSurface !== "dashboard") return;
    const openSettings = () => setSettingsOpen(true);
    window.addEventListener("snipwise-open-settings", openSettings);
    return () => window.removeEventListener("snipwise-open-settings", openSettings);
  }, []);

  useEffect(() => {
    if (!isNative || (nativeSurface !== "dashboard" && nativeSurface !== "shelf")) return;
    const refresh = () => { void updateStatus().then(setReadyUpdate).catch(() => undefined); };
    refresh();
    const timer = window.setInterval(refresh, 30000);
    window.addEventListener("snipwise-update", refresh);
    return () => { window.clearInterval(timer); window.removeEventListener("snipwise-update", refresh); };
  }, [nativeSurface]);

  useEffect(() => {
    if (!isNative || localOnly || nativeSurface !== "dashboard") return;
    const onSync = (event: Event) => {
      const detail = (event as CustomEvent<{ outcome: string; uploadedClips?: number; downloadedClips?: number; uploadedFolders?: number; downloadedFolders?: number }>).detail;
      setSyncHistoryVersion(version => version + 1);
      void syncStatus().then(status => setSyncInfo(current => ({ ...current, status }))).catch(() => undefined);
      if (detail.outcome === "failed") {
        showToast("Sync needs attention · open activity for details", "error");
        return;
      }
      const clips = (detail.uploadedClips ?? 0) + (detail.downloadedClips ?? 0);
      const folders = (detail.uploadedFolders ?? 0) + (detail.downloadedFolders ?? 0);
      showToast(`Sync complete · ${clips} ${clips === 1 ? "clip" : "clips"}, ${folders} ${folders === 1 ? "folder" : "folders"} · ${detail.uploadedClips ?? 0} up, ${detail.downloadedClips ?? 0} down`, "sync");
    };
    window.addEventListener("snipwise-sync", onSync);
    return () => window.removeEventListener("snipwise-sync", onSync);
  }, [nativeSurface]);

  useEffect(() => {
    const syncTheme = (event: StorageEvent) => {
      if (event.key === "snipwise-theme-mode" && (event.newValue === "light" || event.newValue === "dark" || event.newValue === "system")) {
        setThemeMode(event.newValue);
      }
    };
    window.addEventListener("storage", syncTheme);
    return () => window.removeEventListener("storage", syncTheme);
  }, []);

  useEffect(() => localStorage.setItem("snipwise-sidebar-width", String(sidebarWidth)), [sidebarWidth]);

  useEffect(() => {
    if (!scrollWrapperRef.current || !scrollContentRef.current || window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    const lenis = new Lenis({ wrapper: scrollWrapperRef.current, content: scrollContentRef.current, autoRaf: true, duration: 0.8, smoothWheel: true });
    return () => lenis.destroy();
  }, []);

  useEffect(() => {
    if (shelfOpen) requestAnimationFrame(() => shelfSearchRef.current?.focus());
  }, [shelfOpen]);

  useEffect(() => {
    const handler = (event: globalThis.KeyboardEvent) => {
      if ((event.target as HTMLElement)?.closest?.(".shortcut-recorder")) return;
      if ((event.ctrlKey || event.metaKey) && event.shiftKey && event.key.toLowerCase() === "v") {
        event.preventDefault();
        if (isNative) void openShelf();
        else setShelfOpen(open => !open);
        return;
      }
      if (!conversionOpen && (event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        (shelfOpen ? shelfSearchRef : librarySearchRef).current?.focus();
        return;
      }
      if (event.key === "Escape") {
        if (conversionOpen) closeConversion();
        else if (inlineTargetId) setInlineTargetId(null);
        else if (renameFolderTarget) setRenameFolderTarget(null);
        else if (deleteTargetId) setDeleteTargetId(null);
        else if (moveTargetId) setMoveTargetId(null);
        else if (labelTargetId) setLabelTargetId(null);
        else if (bulkDeleteOpen) setBulkDeleteOpen(false);
        else if (bulkLabelOpen) setBulkLabelOpen(false);
        else if (creatingFolder) closeFolderDialog();
        else if (selectionMode) { setSelectionMode(false); setSelectedIds(new Set()); setSelectedId(null); }
        else if (shelfOpen) closeShelf();
        return;
      }
      if (conversionOpen) return;
      if (shelfOpen && (event.key === "ArrowDown" || event.key === "ArrowUp")) {
        event.preventDefault();
        if (!shelfSnips.length) return;
        const current = shelfSnips.findIndex(s => s.id === activeShelfSnip?.id);
        const next = event.key === "ArrowDown" ? (current + 1) % shelfSnips.length : (current - 1 + shelfSnips.length) % shelfSnips.length;
        setSelectedId(shelfSnips[next].id);
        document.getElementById(`shelf-${shelfSnips[next].id}`)?.scrollIntoView({ block: "nearest", inline: "nearest" });
      }
      if (shelfOpen && event.key === "Enter" && document.activeElement === shelfSearchRef.current) {
        event.preventDefault();
        if (activeShelfSnip) void pickSnip(activeShelfSnip);
      }
    };
    window.addEventListener("keydown", handler);
    return () => window.removeEventListener("keydown", handler);
  });

  useEffect(() => {
    if (!isNative || localOnly) return;
    let live = true;
    const refresh = () => void Promise.all([accountStatus(), driveStatus(), syncStatus()])
      .then(([account, drive, status]) => { if (live) setSyncInfo({ ready: account.signedIn && drive.connected, signedIn: account.signedIn, status }); })
      .catch(() => { /* the agent restarts its API on its own; keep the last state */ });
    refresh();
    const timer = window.setInterval(refresh, 5000);
    return () => { live = false; window.clearInterval(timer); };
  }, []);

  // The native drag handle: hide it when content moves under it, and
  // treat its clicks like clicks on the card it covers.
  useEffect(() => {
    if (!isNative) return;
    const hide = () => hideDragHandle();
    window.addEventListener("scroll", hide, true);
    window.addEventListener("resize", hide);
    return () => { window.removeEventListener("scroll", hide, true); window.removeEventListener("resize", hide); };
  }, []);
  useEffect(() => {
    const rejectUnintendedDrop = (event: globalThis.DragEvent) => {
      if (event.target instanceof Element && event.target.closest(".folder-item")) return;
      event.preventDefault();
      if (event.type === "dragover" && event.dataTransfer) event.dataTransfer.dropEffect = "none";
    };
    window.addEventListener("dragover", rejectUnintendedDrop);
    window.addEventListener("drop", rejectUnintendedDrop);
    return () => { window.removeEventListener("dragover", rejectUnintendedDrop); window.removeEventListener("drop", rejectUnintendedDrop); };
  }, []);
  useEffect(() => {
    const onHandleClick = (event: Event) => {
      const { id, double } = (event as CustomEvent<{ id: string; double: boolean }>).detail;
      const snip = snips.find(item => item.id === id);
      if (!snip) return;
      setSelectedId(id);
      if (selectionMode && nativeSurface === "dashboard") {
        if (!double) setSelectedIds(current => { const next = new Set(current); if (next.has(id)) next.delete(id); else next.add(id); return next; });
        hideDragHandle();
      } else if (double) void (nativeSurface === "shelf" ? pickSnip(snip) : copySnip(snip));
    };
    window.addEventListener("snipwise-handle-click", onHandleClick);
    return () => window.removeEventListener("snipwise-handle-click", onHandleClick);
  });

  // One place for every sync entry point: the top bar, a folder, or one clip.
  async function syncScope(scope: { folderId?: string; snipId?: string }, label: string) {
    if (localOnly) return;
    if (!isNative) { showToast("Sync runs in the Windows app"); return; }
    if (!syncInfo.ready) {
      showToast(syncInfo.signedIn ? "Connect Google Drive in Settings to sync" : "Sign in under Settings to sync your clips");
      setSettingsOpen(true);
      return;
    }
    setSyncBusy(true);
    try {
      const result = await runSync(scope);
      if (result.uploaded + result.downloaded === 0) showToast(`${label} is up to date`, "sync");
      const snapshot = await loadLibrary();
      setSnips(snapshot.snips); setFolders(snapshot.folders); setFolderIds(snapshot.folderIds); setFolderItems(snapshot.folderItems);
    } catch (error) {
      showToast(error instanceof Error ? error.message.replace(/^(account|drive|cloud):\s*/i, "") : "Sync failed", "error");
    } finally {
      setSyncBusy(false);
		setSyncHistoryVersion(version => version + 1);
      void syncStatus().then(status => setSyncInfo(current => ({ ...current, status }))).catch(() => undefined);
    }
  }

  function syncLabel(): string {
    if (syncBusy || syncInfo.status?.running) return "Syncing…";
    if (!syncInfo.ready) return syncInfo.signedIn ? "Connect Drive" : "Sync off";
    if (syncInfo.status?.lastError) return "Sync failed · Retry";
    const at = syncInfo.status?.lastSyncAt;
    if (!at) return "Sync now";
    const minutes = Math.max(0, Math.round((Date.now() - Date.parse(at)) / 60000));
    const ago = minutes < 1 ? "just now" : minutes < 60 ? `${minutes}m ago` : minutes < 1440 ? `${Math.round(minutes / 60)}h ago` : `${Math.round(minutes / 1440)}d ago`;
    return `Synced ${ago}${syncInfo.status?.pending ? ` · ${syncInfo.status.pending} changes waiting` : ""}`;
  }

  function showToast(message: string, tone: "default" | "sync" | "error" = "default") {
    setToast(message);
	setToastTone(tone);
    window.clearTimeout(toastTimer.current);
    toastTimer.current = window.setTimeout(() => setToast(""), 2700);
  }

	function selectClip(snip: DemoSnip, event: ReactMouseEvent<HTMLElement> | KeyboardEvent<HTMLElement>) {
		if (selectionMode) {
			if (event.shiftKey && selectedId) {
				const start = librarySnips.findIndex(item => item.id === selectedId);
				const end = librarySnips.findIndex(item => item.id === snip.id);
				if (start >= 0 && end >= 0) setSelectedIds(current => new Set([...current, ...librarySnips.slice(Math.min(start, end), Math.max(start, end) + 1).map(item => item.id)]));
			} else setSelectedIds(current => { const next = new Set(current); if (next.has(snip.id)) next.delete(snip.id); else next.add(snip.id); return next; });
		}
		setSelectedId(snip.id);
	}

	function draggedClipIDs(event: DragEvent<HTMLElement>): string[] {
		const id = event.dataTransfer.getData("application/x-snipwise-snip-id");
		return snips.some(snip => snip.id === id) ? [id] : [];
	}

	async function moveClipsToFolder(ids: string[], folder: string) {
		const unique = [...new Set(ids)].filter(id => snips.some(snip => snip.id === id));
		if (!unique.length) return;
		if (folder !== "Unfiled" && !folderIds.has(folder) && isNative) { showToast("Folder is no longer available; refresh and try again", "error"); return; }
		if (bulkBusy) return;
		setBulkBusy(true);
		try {
			const failed: string[] = [];
			for (const id of unique) {
				if (isNative) try { await moveSnip(id, folderIds.get(folder) ?? ""); } catch { failed.push(id); }
			}
			const moved = unique.filter(id => !failed.includes(id));
			setSnips(current => current.map(snip => moved.includes(snip.id) ? { ...snip, folder } : snip));
			if (failed.length) setSelectedIds(new Set(failed));
			else { setSelectedIds(new Set()); setSelectionMode(false); if (selectionMode) setSelectedId(null); }
			showToast(failed.length ? `${moved.length} of ${unique.length} clips moved; ${failed.length} still selected` : `${moved.length} ${moved.length === 1 ? "clip" : "clips"} moved to ${folder}`, failed.length ? "error" : "default");
		} finally { setBulkBusy(false); }
	}

	async function labelSelectedClips() {
		const label = bulkLabelDraft.trim();
		if (!label || bulkBusy) return;
		const clips = snips.filter(snip => selectedIds.has(snip.id));
		setBulkBusy(true);
		const failed: string[] = [];
		const changed: string[] = [];
		try {
			for (const clip of clips) {
				if (clip.labels?.some(existing => existing.toLowerCase() === label.toLowerCase())) continue;
				try { if (isNative) await changeLabel(clip.id, "add-label", label); changed.push(clip.id); }
				catch { failed.push(clip.id); }
			}
			setSnips(current => current.map(snip => changed.includes(snip.id) ? { ...snip, labels: [...(snip.labels ?? []), label] } : snip));
			setBulkLabelOpen(false);
			setBulkLabelDraft("");
			if (failed.length) setSelectedIds(new Set(failed));
			else { setSelectedIds(new Set()); setSelectionMode(false); setSelectedId(null); }
			showToast(failed.length ? `Label added to ${changed.length}; ${failed.length} clips still selected` : `Label added to ${changed.length} ${changed.length === 1 ? "clip" : "clips"}`, failed.length ? "error" : "default");
		} finally { setBulkBusy(false); }
	}

	async function deleteSelectedClips() {
		if (bulkBusy) return;
		const ids = [...selectedIds].filter(id => snips.some(snip => snip.id === id));
		setBulkBusy(true);
		const failed: string[] = [];
		try {
			for (const id of ids) {
				try { if (isNative) await trashSnip(id); }
				catch { failed.push(id); }
			}
			const removed = ids.filter(id => !failed.includes(id));
			setSnips(current => current.filter(snip => !removed.includes(snip.id)));
			if (selectedId && removed.includes(selectedId)) setSelectedId(null);
			setBulkDeleteOpen(false);
			if (failed.length) setSelectedIds(new Set(failed));
			else { setSelectedIds(new Set()); setSelectionMode(false); setSelectedId(null); }
			showToast(failed.length ? `${removed.length} deleted; ${failed.length} clips still selected` : `${removed.length} ${removed.length === 1 ? "clip" : "clips"} deleted`, failed.length ? "error" : "default");
		} finally { setBulkBusy(false); }
	}

	async function setSelectedFlag(action: "pin" | "favorite", value: boolean) {
		if (bulkBusy) return;
		const clips = selectedSnips.filter(snip => action === "pin" ? snip.pinned !== value : snip.favorite !== value);
		if (!clips.length) { showToast("Selected clips already have that setting"); return; }
		setBulkBusy(true);
		const changed: string[] = [];
		const failed: string[] = [];
		try {
			for (const clip of clips) {
				try { if (isNative) await changeFlag(clip.id, action, value); changed.push(clip.id); }
				catch { failed.push(clip.id); }
			}
			setSnips(current => current.map(snip => changed.includes(snip.id) ? action === "pin" ? { ...snip, pinned: value } : { ...snip, favorite: value } : snip));
			if (failed.length) setSelectedIds(new Set(failed));
			else { setSelectedIds(new Set()); setSelectionMode(false); setSelectedId(null); }
			const label = action === "pin" ? value ? "pinned" : "unpinned" : value ? "added to favorites" : "removed from favorites";
			showToast(failed.length ? `${changed.length} ${label}; ${failed.length} clips still selected` : `${changed.length} ${changed.length === 1 ? "clip" : "clips"} ${label}`, failed.length ? "error" : "default");
		} finally { setBulkBusy(false); }
	}

  async function updateSettings(changes: Partial<LocalSettings>) {
    if (settingsSaving) return;
    const previous = settings;
    const next = { ...settings, ...changes };
    setSettings(next);
    if (changes.theme) setThemeMode(changes.theme);
    if (!isNative) return;
    setSettingsSaving(true);
    try {
      const saved = await saveSettings({ theme: next.theme, shortcut: next.shortcut, retention: next.retention, startAtLogin: next.startAtLogin, mascotEnabled: next.mascotEnabled, mascotCorner: next.mascotCorner, syncMode: next.syncMode, soundEnabled: next.soundEnabled, pasteOnPick: next.pasteOnPick, inlineEnabled: next.inlineEnabled, inlineExcludedApps: next.inlineExcludedApps });
      setSettings(saved);
      if (window.__SNIPWISE__) window.__SNIPWISE__.shortcut = saved.activeShortcut;
      if (changes.retention && changes.retention !== previous.retention && changes.retention !== "never") {
        try {
          const removed = await cleanupHistory();
          const snapshot = await loadLibrary();
          setSnips(snapshot.snips);
          showToast(removed ? `Cleaned up ${removed} old ${removed === 1 ? "clip" : "clips"}` : "No clips needed cleanup");
        } catch { showToast("Setting saved; cleanup will retry on next launch"); }
      } else showToast("Settings saved");
    } catch (error) {
      setSettings(previous);
      setThemeMode(previous.theme);
      showToast(error instanceof Error ? error.message : "Could not save settings");
    } finally {
      setSettingsSaving(false);
    }
  }

  async function cleanupNow() {
    if (!isNative) { showToast("Local preview has no saved history"); return; }
    try {
      const removed = await cleanupHistory();
      const snapshot = await loadLibrary();
      setSnips(snapshot.snips);
      showToast(removed ? `Cleaned up ${removed} old ${removed === 1 ? "clip" : "clips"}` : "No clips needed cleanup");
    } catch (error) { showToast(error instanceof Error ? error.message : "Could not clean history"); }
  }

  function closeShelf() {
    if (isNative && nativeSurface === "shelf") void hideWindow();
    else setShelfOpen(false);
  }

  function closeConversion() {
    setConversionOpen(false);
    if (isNative && nativeSurface === "shelf") void conversionAction("close");
  }

  function closeFolderDialog() {
    setCreatingFolder(false);
    setFolderForSnipId(null);
    setNewFolder("");
    setNewFolderParent("");
  }

  async function copyValue(value: string, label = "Copied to clipboard"): Promise<boolean> {
    try {
      if (isNative) await copyText(value);
      else await navigator.clipboard.writeText(value);
      showToast(label);
      return true;
    } catch {
      showToast("Could not copy this result");
      return false;
    }
  }

  // Picking in the dock is the Win+V habit: paste into the app the dock was
  // opened from (falls back to a plain copy when there is no such app).
  async function pickSnip(snip: DemoSnip) {
    if (!isNative || nativeSurface !== "shelf") { await copySnip(snip); return; }
    try {
      const pasted = await pasteSnip(snip.id);
      if (!pasted) showToast(`${snip.title} copied`);
    } catch (error) { showToast(error instanceof Error ? error.message : "Could not paste clip"); }
  }

  async function copySnip(snip: DemoSnip) {
    if (isNative) {
      try { await restoreSnip(snip.id); showToast(`${snip.title} copied`); }
      catch (error) { showToast(error instanceof Error ? error.message : "Could not copy clip"); }
      return;
    }
    if (snip.type === "image") {
      showToast("Image copy connects to the native agent next");
      return;
    }
    await copyValue(snip.content, `${snip.title} copied`);
  }

  async function copyQrImage(dataUrl: string): Promise<boolean> {
    try {
      const blob = pngDataUrlToBlob(dataUrl);
      if (isNative) await copyImage(blob);
      else await navigator.clipboard.write([new ClipboardItem({ "image/png": blob })]);
      showToast("Image copied");
      return true;
    } catch (error) {
      showToast(error instanceof Error ? error.message : "Could not copy image. Try downloading it.");
      return false;
    }
  }

  function startSidebarResize(event: ReactPointerEvent<HTMLButtonElement>) {
    if (event.button !== 0) return;
    event.preventDefault();
    document.body.style.userSelect = "none";
    const move = (pointer: PointerEvent) => setSidebarWidth(Math.max(216, Math.min(340, pointer.clientX)));
    const stop = () => {
      document.body.style.userSelect = "";
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", stop);
      window.removeEventListener("pointercancel", stop);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", stop, { once: true });
    window.addEventListener("pointercancel", stop, { once: true });
  }

  function updateSnip(id: string, changes: Partial<DemoSnip>) {
    setSnips(current => current.map(s => s.id === id ? { ...s, ...changes } : s));
    if (!isNative) return;
    const previous = snips.find(snip => snip.id === id);
    const persist = async () => {
      if (changes.pinned !== undefined) await changeFlag(id, "pin", changes.pinned);
      if (changes.favorite !== undefined) await changeFlag(id, "favorite", changes.favorite);
      if (changes.folder !== undefined) await moveSnip(id, folderIds.get(changes.folder) ?? "");
      if (changes.title !== undefined) await renameSnip(id, changes.title);
      if (changes.labels && previous) {
        for (const label of changes.labels.filter(label => !previous.labels?.includes(label))) await changeLabel(id, "add-label", label);
        for (const label of (previous.labels ?? []).filter(label => !changes.labels?.includes(label))) await changeLabel(id, "remove-label", label);
      }
    };
    void persist().catch(error => showToast(error instanceof Error ? error.message : "Could not save clip"));
  }

  async function deleteClip() {
    if (!deleteTargetId) return;
    try {
      if (isNative) await trashSnip(deleteTargetId);
      setSnips(current => current.filter(snip => snip.id !== deleteTargetId));
      if (selectedId === deleteTargetId) setSelectedId(null);
      setDeleteTargetId(null);
      showToast("Clip deleted");
    } catch (error) {
      showToast(error instanceof Error ? error.message : "Could not delete clip");
    }
  }

  async function saveRename() {
    if (!renameTarget) return;
    const title = renameDraft.trim().replace(/\s+/g, " ");
    if (!title || title === renameTarget.title) { setRenameTargetId(null); return; }
    try {
      if (isNative) await renameSnip(renameTarget.id, title);
      setSnips(current => current.map(snip => snip.id === renameTarget.id ? { ...snip, title } : snip));
      setRenameTargetId(null);
      showToast("Clip renamed");
    } catch (error) { showToast(error instanceof Error ? error.message : "Could not rename clip"); }
  }

  function startDrag(event: DragEvent<HTMLElement>, snip: DemoSnip) {
    if (snip.type === "image") {
      // Chromium's DownloadURL drag hands other apps a real PNG file (a
      // virtual file Explorer, Slack, Teams and mail clients accept). Tested
      // with a real mouse drag into Explorer. A plain File in the
      // DataTransfer, or the host OLE source, never reached the target from
      // inside WebView2.
      const dataURL = dragImageDataURL(snip.id) ?? (snip.imageUrl?.startsWith("data:") ? snip.imageUrl : undefined);
      if (!dataURL) {
        event.preventDefault();
        return;
      }
      const fileName = `${(snip.title || "snipwise-image").replace(/[^\w\- ]+/g, "").trim().slice(0, 60) || "snipwise-image"}.png`;
      // DownloadURL only: adding text/html makes Explorer take the HTML and
      // create no file (verified with a real drag).
      event.dataTransfer.setData("DownloadURL", `image/png:${fileName}:${dataURL}`);
      event.dataTransfer.effectAllowed = nativeSurface === "shelf" ? "copy" : "copyMove";
      if (nativeSurface !== "shelf") event.dataTransfer.setData("application/x-snipwise-snip-id", snip.id);
      return;
    }
		event.dataTransfer.effectAllowed = nativeSurface === "shelf" ? "copy" : "copyMove";
		event.dataTransfer.setData("text/plain", snip.content);
		if (snip.type === "link") event.dataTransfer.setData("text/uri-list", snip.content);
		if (nativeSurface !== "shelf") event.dataTransfer.setData("application/x-snipwise-snip-id", snip.id);
  }

	function startDockMove(event: ReactPointerEvent<HTMLDivElement>) {
		if (islandSurface || !isNative || nativeSurface !== "shelf" || event.button !== 0 || (event.target as HTMLElement).closest("button")) return;
		dockDragging.current = true;
		setDockEdge("free");
		event.currentTarget.setPointerCapture(event.pointerId);
		void dockAction("drag-start");
	}
	function moveDock() {
		if (!dockDragging.current || !isNative || dockMovePending.current) return;
		dockMovePending.current = true;
		void dockAction("drag-move").finally(() => { dockMovePending.current = false; });
	}
	function stopDockMove() {
		if (!dockDragging.current) return;
		dockDragging.current = false;
		if (isNative) void dockAction("drag-end");
	}

  async function addFolder() {
    const name = newFolder.trim();
    if (!name) return;
    if (name.includes("/") || name.includes("\\") || name === "Unfiled") {
      showToast("Use a folder name without slashes or ‘Unfiled’");
      return;
    }
    const path = newFolderParent ? `${newFolderParent} / ${name}` : name;
    if (folders.some(folder => folder.toLowerCase() === path.toLowerCase())) {
      showToast("A folder with that name already exists here");
      return;
    }
    if (isNative) {
      try {
        await createFolder(name, folderIds.get(newFolderParent) ?? "");
        let snapshot = await loadLibrary();
        if (folderForSnipId) {
          await moveSnip(folderForSnipId, snapshot.folderIds.get(path) ?? "");
          snapshot = await loadLibrary();
          setSnips(snapshot.snips);
        }
        setFolders(snapshot.folders);
        setFolderIds(snapshot.folderIds);
        setFolderItems(snapshot.folderItems);
      } catch (error) { showToast(error instanceof Error ? error.message : "Could not create folder"); return; }
    } else {
      setFolders(current => ["Unfiled", ...[...current.filter(folder => folder !== "Unfiled"), path].sort((a, b) => a.localeCompare(b))]);
      setFolderItems(current => [...current, { id: path, name, parentId: newFolderParent, path, depth: newFolderParent ? (current.find(item => item.path === newFolderParent)?.depth ?? 0) + 1 : 0 }].sort((a, b) => a.path.localeCompare(b.path)));
      if (folderForSnipId) updateSnip(folderForSnipId, { folder: path });
    }
    if (nativeSurface !== "shelf") setSection(path);
    setNewFolder("");
    setCreatingFolder(false);
    setFolderForSnipId(null);
    setNewFolderParent("");
    showToast(`${name} folder created`);
  }

  async function saveFolderRename() {
    const target = renameFolderTarget;
    if (!target) return;
    const name = renameFolderDraft.trim().replace(/\s+/g, " ");
    if (!name || name === target.name) { setRenameFolderTarget(null); return; }
    if (name.includes("/") || name.includes("\\") || name.toLowerCase() === "unfiled") { showToast("Use a folder name without slashes or ‘Unfiled’"); return; }
    const parentPath = folderItems.find(item => item.id === target.parentId)?.path ?? "";
    const nextPath = parentPath ? `${parentPath} / ${name}` : name;
    if (folders.some(folder => folder !== target.path && folder.toLowerCase() === nextPath.toLowerCase())) { showToast("A folder with that name already exists here"); return; }
    try {
      if (isNative) {
        await renameFolder(target.id, name);
        const snapshot = await loadLibrary();
        setSnips(snapshot.snips);
        setFolders(snapshot.folders);
        setFolderIds(snapshot.folderIds);
        setFolderItems(snapshot.folderItems);
      } else {
        setSnips(current => current.map(snip => ({ ...snip, folder: renamedFolderPath(snip.folder, target.path, nextPath) })));
        setFolders(current => current.map(folder => renamedFolderPath(folder, target.path, nextPath)));
        setFolderItems(current => current.map(folder => ({ ...folder, path: renamedFolderPath(folder.path, target.path, nextPath), name: folder.id === target.id ? name : folder.name })));
        setFolderIds(current => new Map([...current].map(([path, id]) => [renamedFolderPath(path, target.path, nextPath), id])));
      }
      setSection(current => renamedFolderPath(current, target.path, nextPath));
      setLibraryFolder(current => renamedFolderPath(current, target.path, nextPath));
      setShelfFolder(current => renamedFolderPath(current, target.path, nextPath));
      setNewFolderParent(current => renamedFolderPath(current, target.path, nextPath));
      setCollapsedFolders(current => new Set([...current].map(path => renamedFolderPath(path, target.path, nextPath))));
      setRenameFolderTarget(null);
      showToast(`Folder renamed to ${name}`);
    } catch (error) { showToast(error instanceof Error ? error.message : "Could not rename folder"); }
  }

  async function openInline(id: string) {
    if (!isNative) { showToast("Inline shortcuts run in the Windows app"); return; }
    try {
      const shortcuts = await loadInlineShortcuts();
      setInlineShortcuts(shortcuts);
      const current = shortcuts.find(item => item.snipId === id);
      setInlineFromSelection(false);
      setInlineDraft(current?.alias ?? "");
      setInlineIDsDraft(current?.snipIds?.length ? current.snipIds : [id]);
      setInlineTargetId(id);
    } catch (error) { showToast(error instanceof Error ? error.message : "Could not load shortcuts"); }
  }

  async function openInlineForSelection() {
    const ids = selectedSnips.map(snip => snip.id);
    if (ids.length === 0 || ids.length > 5) { showToast("Select 1–5 clips for one shortcut"); return; }
    if (!isNative) { showToast("Inline shortcuts run in the Windows app"); return; }
    try {
      const shortcuts = await loadInlineShortcuts();
      const owner = ids.find(id => !shortcuts.some(shortcut => shortcut.snipId === id));
      if (!owner) { showToast("These clips already own shortcuts; edit one in Settings"); return; }
      setInlineShortcuts(shortcuts);
      setInlineFromSelection(true);
      setInlineDraft("");
      setInlineIDsDraft(ids);
      setInlineTargetId(owner);
    } catch (error) { showToast(error instanceof Error ? error.message : "Could not load shortcuts"); }
  }

  async function saveInline() {
    if (!inlineTargetId || inlineSaving) return;
    setInlineSaving(true);
    try {
      const alias = inlineDraft.trim().replace(/^;/, "").toLowerCase();
      await saveInlineShortcut(inlineTargetId, alias, inlineIDsDraft);
      setInlineShortcuts(await loadInlineShortcuts());
      setInlineTargetId(null);
      if (inlineFromSelection) { setSelectionMode(false); setSelectedIds(new Set()); setSelectedId(null); setInlineFromSelection(false); }
      showToast(alias ? `Inline shortcut ;${alias} saved` : "Inline shortcut removed");
    } catch (error) { showToast(error instanceof Error ? error.message : "Could not save shortcut"); }
    finally { setInlineSaving(false); }
  }

  async function removeInline(id: string) {
    try {
      await saveInlineShortcut(id, "");
      setInlineShortcuts(await loadInlineShortcuts());
      showToast("Inline shortcut removed");
    } catch (error) { showToast(error instanceof Error ? error.message : "Could not remove shortcut"); }
  }

  async function startUpdate() {
    if (installingUpdate) return;
    setInstallingUpdate(true);
    try { await installUpdate(); }
    catch (error) {
      showToast(error instanceof Error ? error.message : "Could not start update", "error");
      setInstallingUpdate(false);
    }
  }

  const cardProps = (snip: DemoSnip) => ({
    snip,
    selected: selectionMode ? selectedIds.has(snip.id) : selectedId === snip.id,
		selectionActive: selectionMode,
		onSelect: (event: ReactMouseEvent<HTMLElement> | KeyboardEvent<HTMLElement>) => { if (!selectionMode || event.detail < 2) selectClip(snip, event); },
    onCopy: () => void copySnip(snip),
    onPin: () => updateSnip(snip.id, { pinned: !snip.pinned }),
    onFavorite: () => updateSnip(snip.id, { favorite: !snip.favorite }),
    onMove: () => setMoveTargetId(snip.id),
    onAddLabel: () => { setLabelTargetId(snip.id); setLabelDraft(""); },
    onNewFolder: () => { setFolderForSnipId(snip.id); setCreatingFolder(true); },
    onRename: () => { setRenameTargetId(snip.id); setRenameDraft(snip.title); },
    onDelete: () => setDeleteTargetId(snip.id),
    onConvert: () => { if (isNative && nativeSurface === "shelf") void openConversion(snip.id); else { setSelectedId(snip.id); setConversionOpen(true); } },
    onInline: () => void openInline(snip.id),
    onDrag: (event: DragEvent<HTMLElement>) => startDrag(event, snip),
    onPick: () => { if (!selectionMode) void (nativeSurface === "shelf" ? pickSnip(snip) : copySnip(snip)); },
    onPreviewHover: isNative && (nativeSurface === "shelf" || (nativeSurface === "dashboard" && !selectionMode)) ? (element: HTMLElement) => showDragHandle(snip.id, nativeSurface, element) : undefined,
    onSync: isNative && !localOnly ? () => void syncScope({ snipId: snip.id }, `“${snip.title}”`) : undefined,
    layered: view === "grid" && nativeSurface !== "shelf",
  });

  return (
    <div className={`app-shell ${selected && !selectionMode && !settingsOpen ? "has-detail" : ""} ${nativeSurface === "shelf" ? `shelf-only native-dock ${conversionOpen ? "is-converting" : ""}` : ""} ${isNative && nativeSurface === "dashboard" ? "native-dashboard" : ""}`} style={{ "--sidebar-width": `${sidebarWidth}px` } as CSSProperties}>
      {isNative && nativeSurface === "dashboard" && <div className="window-titlebar" onPointerDown={event => { if (event.button === 0 && !(event.target as HTMLElement).closest("button")) void dashboardAction("drag"); }}><Brand compact /><span className="window-titlebar-label">Dashboard</span><div className="window-titlebar-controls"><button type="button" aria-label="Minimize dashboard" title="Minimize" onClick={() => void dashboardAction("minimize")}><Minimize2 size={14} /></button><button type="button" aria-label="Maximize or restore dashboard" title="Maximize or restore" onClick={() => void dashboardAction("maximize")}><Square size={13} /></button><button type="button" className="window-close" aria-label="Close dashboard" title="Close dashboard" onClick={() => void dashboardAction("close")}><X size={15} /></button></div></div>}
      <aside className="sidebar">
        <div className="sidebar-brand"><Brand /><button type="button" className="icon-button sidebar-collapse" aria-label="Open settings" onClick={() => setSettingsOpen(true)}><Settings size={18} /></button></div>
        <div className="sidebar-group-label">Dashboard</div>
        <nav className="sidebar-nav" aria-label="Dashboard views">
          <button type="button" className={`sidebar-item ${!settingsOpen && section === "all" ? "is-active" : ""}`} onClick={() => { setSettingsOpen(false); setSection("all"); }}><LayoutGrid size={17} />All clips<span>{snips.length}</span></button>
          <button type="button" className={`sidebar-item ${!settingsOpen && section === "pinned" ? "is-active" : ""}`} onClick={() => { setSettingsOpen(false); setSection("pinned"); }}><Pin size={17} />Pinned<span>{snips.filter(s => s.pinned).length}</span></button>
          <button type="button" className={`sidebar-item ${!settingsOpen && section === "favorites" ? "is-active" : ""}`} onClick={() => { setSettingsOpen(false); setSection("favorites"); }}><Heart size={17} />Favorites<span>{snips.filter(s => s.favorite).length}</span></button>
        </nav>
        <div className="sidebar-group-label folder-label"><span>Folders</span><button type="button" aria-label="Create folder" title="Create folder" onClick={() => setCreatingFolder(true)}><Plus size={16} /></button></div>
        <nav className="sidebar-nav" aria-label="Folders">
          {[{ id: "", name: "Unfiled", parentId: "", path: "Unfiled", depth: 0 }, ...folderItems].filter(folder => !folderItems.some(parent => collapsedFolders.has(parent.path) && folder.path.startsWith(`${parent.path} / `))).map(folder => <div className={`sidebar-folder-row ${folder.id ? "has-folder-actions" : ""}`} key={folder.id || "unfiled"} style={{ "--folder-indent": `${folder.depth * 15}px` } as CSSProperties}><button type="button" className={`sidebar-item folder-item ${!settingsOpen && section === folder.path ? "is-active" : ""} ${dropFolder === folder.path ? "is-drop-target" : ""}`} title={folder.path} onClick={() => { setSettingsOpen(false); setSection(folder.path); }} onKeyDown={event => { if (event.key === "ArrowLeft" || event.key === "ArrowRight") { setCollapsedFolders(current => { const next = new Set(current); if (event.key === "ArrowLeft") next.add(folder.path); else next.delete(folder.path); return next; }); } }} onDragOver={event => { if (event.dataTransfer.types.includes("application/x-snipwise-snip-id")) { event.preventDefault(); event.dataTransfer.dropEffect = "move"; setDropFolder(folder.path); } }} onDragLeave={() => setDropFolder(current => current === folder.path ? null : current)} onDrop={event => { event.preventDefault(); setDropFolder(null); const ids = draggedClipIDs(event); if (ids.length) void moveClipsToFolder(ids, folder.path); }}>{folder.id && folderItems.some(child => child.parentId === folder.id) ? <span className="folder-disclosure" aria-hidden="true" onClick={event => { event.stopPropagation(); setCollapsedFolders(current => { const next = new Set(current); if (next.has(folder.path)) next.delete(folder.path); else next.add(folder.path); return next; }); }}><ChevronDown size={13} className={collapsedFolders.has(folder.path) ? "is-collapsed" : ""} /></span> : <span className="folder-disclosure" aria-hidden="true" />}<Folder size={16} /><span className="folder-row-name">{folder.name}</span><span className="folder-row-count">{snips.filter(s => s.folder === folder.path || s.folder.startsWith(`${folder.path} / `)).length}</span></button>{folder.id && <button type="button" className="folder-rename" title={`Rename ${folder.path}`} aria-label={`Rename ${folder.path}`} onClick={() => { setRenameFolderTarget(folder); setRenameFolderDraft(folder.name); }}><Pencil size={13} /></button>}{folder.id && <button type="button" className="folder-add-child" title={`New folder inside ${folder.path}`} aria-label={`New folder inside ${folder.path}`} onClick={() => { setNewFolderParent(folder.path); setCreatingFolder(true); }}><Plus size={14} /></button>}</div>)}
        </nav>
        <button type="button" className="sidebar-new-folder" onClick={() => setCreatingFolder(true)}><Plus size={16} /> New folder</button>
        <div className="sidebar-bottom"><div className="sidebar-local"><HardDrive size={15} /><span>{isNative ? "On this device" : "Local preview"} · {snips.length} clips</span></div><button type="button" className={`sidebar-settings ${settingsOpen ? "is-active" : ""}`} onClick={() => setSettingsOpen(true)}><Settings size={17} /> Settings</button></div>
        <button type="button" className="sidebar-resizer" aria-label="Resize sidebar" title="Drag to resize sidebar; double click to reset" onPointerDown={startSidebarResize} onDoubleClick={() => setSidebarWidth(254)} onKeyDown={event => { if (event.key === "ArrowLeft") setSidebarWidth(width => Math.max(216, width - 16)); if (event.key === "ArrowRight") setSidebarWidth(width => Math.min(340, width + 16)); }}><Grip size={14} /></button>
      </aside>

      <main className="main-area" ref={scrollWrapperRef}><div className="main-scroll-content" ref={scrollContentRef}>
        <header className="topbar"><div className="breadcrumb">Workspace <span>/</span> <strong>{settingsOpen ? "Settings" : section === "all" ? "All clips" : section === "pinned" ? "Pinned" : section === "favorites" ? "Favorites" : section}</strong></div><div className="topbar-actions">{isNative && !localOnly ? <button type="button" className={`sync-pill ${!syncInfo.ready ? "is-off" : ""} ${syncInfo.status?.lastError ? "is-error" : ""}`} title="Open sync activity and history" aria-expanded={syncHistoryOpen} onClick={() => setSyncHistoryOpen(open => !open)}>{syncInfo.ready ? <Cloud size={14} /> : <CloudOff size={14} />}{syncLabel()}<ChevronDown size={13} /></button> : !isNative ? <span className="preview-indicator"><span /> UI preview · sample clips</span> : null}{isNative && <button type="button" className={`icon-button pal-toggle ${settings.mascotEnabled ? "is-active" : ""}`} title={settings.mascotEnabled ? "Hide pixel pal" : "Show pixel pal"} aria-label={settings.mascotEnabled ? "Hide pixel pal" : "Show pixel pal"} aria-pressed={settings.mascotEnabled} onClick={() => void updateSettings({ mascotEnabled: !settings.mascotEnabled })}><Smile size={18} /></button>}{isNative && readyUpdate?.available && <button type="button" className="icon-button update-available-button" aria-label={installingUpdate ? "Installing update" : `Install SnipWise ${readyUpdate.version}`} title={installingUpdate ? "Installing update…" : `Install SnipWise ${readyUpdate.version}`} disabled={installingUpdate} onClick={() => void startUpdate()}><ArrowDownToLine size={18} /></button>}<button type="button" className="icon-button theme-button" aria-label={theme === "light" ? "Switch to dark theme" : "Switch to light theme"} onClick={() => void updateSettings({ theme: theme === "light" ? "dark" : "light" })}>{theme === "light" ? <Moon size={18} /> : <Sun size={18} />}</button>{!localOnly && <span className="topbar-avatar">A</span>}</div></header>
        {isNative && nativeSurface === "dashboard" && readyUpdate?.available && readyUpdate.version !== deferredUpdate && <div className="folder-dialog-scrim"><section className="folder-dialog" role="alertdialog" aria-modal="true" aria-labelledby="update-dialog-title"><div className="folder-dialog-top"><span className="folder-dialog-icon"><ArrowDownToLine size={19} /></span></div><h2 id="update-dialog-title">A new SnipWise is ready</h2><p>Version {readyUpdate.version} has downloaded and been verified. Install it now to get the latest features. Your local clips will stay saved.</p><div className="folder-dialog-actions"><button type="button" className="button-secondary" disabled={installingUpdate} onClick={() => { setDeferredUpdate(readyUpdate.version); localStorage.setItem("snipwise-deferred-update", readyUpdate.version); }}>Later</button><button type="button" className="button-primary" disabled={installingUpdate} onClick={() => void startUpdate()}>{installingUpdate ? "Installing…" : "Install update"}</button></div></section></div>}
        {settingsOpen ? <SettingsPage settings={settings} saving={settingsSaving} onChange={changes => void updateSettings(changes)} onCleanup={() => void cleanupNow()} folderIds={folderIds} snips={snips} inlineShortcuts={inlineShortcuts} onEditInline={id => void openInline(id)} onRemoveInline={id => void removeInline(id)} /> : <div className="main-content"><div className="page-heading"><div><h1>{section === "all" ? "Your clips." : section === "favorites" ? "Favorites." : section === "pinned" ? "Pinned." : (folderItems.find(item => item.path === section)?.name ?? section) + "."}</h1><p>{section === "all" ? `${snips.length.toLocaleString()} clips, newest first. Drag any card into another app.` : section === "pinned" ? "Clips you keep at the front of the dock." : section === "favorites" ? "The clips you reach for most." : `${snips.filter(s => inFolderPath(s.folder, section)).length.toLocaleString()} clips in this folder.`}</p></div><div className="page-heading-actions">{folderIds.has(section) && <button type="button" className="open-shelf-button" onClick={() => { const folder = folderItems.find(item => item.path === section); if (folder) { setRenameFolderTarget(folder); setRenameFolderDraft(folder.name); } }}><Pencil size={15} /> Rename folder</button>}{isNative && !localOnly && folderIds.has(section) && <button type="button" className="open-shelf-button sync-folder-button" disabled={syncBusy} onClick={() => void syncScope({ folderId: folderIds.get(section) }, `“${section}”`)}><CloudUpload size={17} /> Sync folder</button>}<button type="button" className="open-shelf-button" onClick={() => isNative ? void openShelf() : setShelfOpen(true)}><Keyboard size={17} /> Open dock <span className="kbd">{isNative ? settings.activeShortcut : "Ctrl ⇧ V"}</span></button></div></div>
        <div className="library-toolbar"><label className="library-search"><Search size={17} /><input ref={librarySearchRef} value={libraryQuery} onChange={event => setLibraryQuery(event.target.value)} placeholder="Search your clips…" aria-label="Search library" /><span className="kbd">Ctrl K</span></label><div className="toolbar-right"><FolderPicker label="Filter by folder" value={libraryFolder} items={folderItems} onChange={setLibraryFolder} className="label-select" all />{sources.length > 1 && <SelectMenu label="Filter by source app" value={sourceFilter} options={[{ value: "all", label: "All apps" }, ...sources.map(source => ({ value: source, label: source }))]} onChange={setSourceFilter} icon={SlidersHorizontal} className="source-select" />}<div className="view-toggle" role="group" aria-label="Layout"><button type="button" className={view === "grid" ? "is-active" : ""} aria-label="Grid view" onClick={() => setView("grid")}><LayoutGrid size={17} /></button><button type="button" className={view === "list" ? "is-active" : ""} aria-label="List view" onClick={() => setView("list")}><List size={17} /></button></div></div></div>
        <div className="library-filters"><FilterChips value={libraryType} onChange={setLibraryType} counts={libraryCounts} /></div>
        <div className="library-section-heading">
          <div><Clock3 size={16} /><span>{section === "all" ? "Recent clips" : section}</span><span className="result-count">{librarySnips.length}</span></div>
          <div className="library-selection-actions">
            {selectionMode ? <>
              <span className="selection-count">{selectedIds.size} selected</span>
              {selectedIds.size > 0 && <>
                <SelectionMove items={folderItems} onMove={folder => void moveClipsToFolder([...selectedIds], folder)} />
                <BulkActionMenu count={selectedIds.size} allFavorite={selectedSnips.length > 0 && selectedSnips.every(snip => snip.favorite)} allPinned={selectedSnips.length > 0 && selectedSnips.every(snip => snip.pinned)} busy={bulkBusy} onLabel={() => { setBulkLabelDraft(""); setBulkLabelOpen(true); }} onInline={() => void openInlineForSelection()} onFavorite={() => void setSelectedFlag("favorite", !selectedSnips.every(snip => snip.favorite))} onPin={() => void setSelectedFlag("pin", !selectedSnips.every(snip => snip.pinned))} onDelete={() => setBulkDeleteOpen(true)} />
              </>}
              <button type="button" className="button-secondary selection-done" disabled={bulkBusy} onClick={() => { setSelectionMode(false); setSelectedIds(new Set()); setSelectedId(null); }}><Check size={14} />Done</button>
            </> : <>
              <button type="button" className="button-secondary selection-mode-trigger" onClick={() => { setSelectionMode(true); setSelectedIds(new Set()); setSelectedId(null); }}><Square size={14} />Select clips</button>
              <SelectMenu label="Sort clips" value={sortOrder} options={[{ value: "newest", label: "Newest first" }, { value: "oldest", label: "Oldest first" }, { value: "title", label: "Title A–Z" }]} onChange={value => setSortOrder(value as typeof sortOrder)} className="sort-select" />
            </>}
          </div>
        </div>
        {librarySnips.length ? <div className={`card-grid ${view === "list" ? "card-list" : ""}`}>{librarySnips.map(snip => <SnipCard key={snip.id} {...cardProps(snip)} />)}</div> : <EmptyState title="Nothing here yet" detail="Try another search or filter, or save a clip to this folder." action={<button type="button" className="button-secondary" onClick={() => { setLibraryQuery(""); setLibraryType("all"); setSourceFilter("all"); setLibraryFolder("all"); setSection("all"); }}>Clear filters</button>} />}
        </div>}
      </div></main>

      {selected && !selectionMode && !settingsOpen && <DetailPanel snip={selected} onSync={isNative && !localOnly ? () => void syncScope({ snipId: selected.id }, `“${selected.title}”`) : undefined} onClose={() => setSelectedId(null)} onCopy={() => void copySnip(selected)} onConvert={() => setConversionOpen(true)} onPin={() => updateSnip(selected.id, { pinned: !selected.pinned })} onFavorite={() => updateSnip(selected.id, { favorite: !selected.favorite })} onDelete={() => setDeleteTargetId(selected.id)} folders={folders} folderItems={folderItems} onInline={() => void openInline(selected.id)} onMove={folder => updateSnip(selected.id, { folder })} onCreateFolder={() => { setFolderForSnipId(selected.id); setCreatingFolder(true); }} onAddLabel={label => { if (selected.labels?.some(existing => existing.toLowerCase() === label.toLowerCase())) { showToast("That label is already on this clip"); return; } updateSnip(selected.id, { labels: [...(selected.labels ?? []), label] }); }} onRemoveLabel={label => updateSnip(selected.id, { labels: selected.labels?.filter(existing => existing !== label) })} />}

      {shelfOpen && <div className="shelf-scrim" onMouseDown={closeShelf}><section className="quick-shelf dock-top" role="dialog" aria-modal="true" aria-label="Quick dock" onMouseDown={event => event.stopPropagation()}><div className="shelf-top" onPointerDown={startDockMove} onPointerMove={moveDock} onPointerUp={stopDockMove} onPointerCancel={stopDockMove}><div className="shelf-brand min-w-0"><Brand compact /></div><div className="shelf-top-actions"><button type="button" className={`shelf-icon ${dockEdge === "top" ? "is-active" : ""}`} title="Stick dock to top" aria-label="Stick dock to top" aria-pressed={dockEdge === "top"} onClick={() => { setDockEdge("top"); if (isNative) void dockAction("top"); }}><PanelTop size={16} strokeWidth={1.75} /></button><button type="button" className={`shelf-icon ${dockEdge === "bottom" ? "is-active" : ""}`} title="Stick dock to bottom" aria-label="Stick dock to bottom" aria-pressed={dockEdge === "bottom"} onClick={() => { setDockEdge("bottom"); if (isNative) void dockAction("bottom"); }}><PanelBottom size={16} strokeWidth={1.75} /></button>{isNative && readyUpdate?.available && <button type="button" className="shelf-icon update-available-button" aria-label={installingUpdate ? "Installing update" : `Install SnipWise ${readyUpdate.version}`} title={installingUpdate ? "Installing update…" : `Install SnipWise ${readyUpdate.version}`} disabled={installingUpdate} onClick={() => void startUpdate()}><ArrowDownToLine size={16} /></button>}<button type="button" className="shelf-icon" title="Toggle theme" aria-label="Toggle theme" onClick={() => void updateSettings({ theme: theme === "light" ? "dark" : "light" })}>{theme === "light" ? <Moon size={16} /> : <Sun size={16} />}</button><button type="button" className="shelf-icon" title="Close dock" aria-label="Close dock" onClick={closeShelf}><X size={17} /></button></div></div><div className="shelf-search-row"><label className="shelf-search"><Search size={19} /><input ref={shelfSearchRef} value={shelfQuery} onChange={event => setShelfQuery(event.target.value)} placeholder="Search clips" aria-label="Search quick shelf" /><span className="kbd">ESC</span></label><FolderPicker label="Filter dock by folder" value={shelfFolder} items={folderItems} onChange={setShelfFolder} className="shelf-folder-select" all /><SelectMenu label="Filter dock clips" value={shelfPriority} options={[{ value: "all", label: "All clips" }, { value: "pinned", label: `Pinned (${snips.filter(s => s.pinned && (shelfFolder === "all" || inFolderPath(s.folder, shelfFolder))).length})` }, { value: "starred", label: `Favorites (${snips.filter(s => s.favorite && (shelfFolder === "all" || inFolderPath(s.folder, shelfFolder))).length})` }]} onChange={value => setShelfPriority(value as PriorityFilter)} icon={SlidersHorizontal} className="shelf-priority-select" /></div><div className="shelf-filter-row"><FilterChips value={shelfType} onChange={setShelfType} counts={shelfCounts} /></div>{shelfSnips.length ? <div className="shelf-cards">{shelfSnips.map(snip => <div className="shrink-0" key={snip.id} id={`shelf-${snip.id}`}><SnipCard {...cardProps(snip)} selected={snip.id === activeShelfSnip?.id} compact /></div>)}</div> : <div className="shelf-empty"><EmptyState title="No matching clips" detail="Try a different word or category." /></div>}
      <div className="shelf-bottom"><div className="shelf-selection">{activeShelfSnip ? <><span className={`selection-icon type-${activeShelfSnip.type}`}><TypeIcon type={activeShelfSnip.type} size={17} /></span><span><strong>{activeShelfSnip.title}</strong><small>{activeShelfSnip.source} · {activeShelfSnip.age}</small></span></> : <span><strong>Select a clip</strong><small>Preview and copy in one step</small></span>}</div><div className="shelf-bottom-actions">{activeShelfSnip && <button type="button" className="button-secondary shelf-convert" onClick={() => { if (isNative && nativeSurface === "shelf") void openConversion(activeShelfSnip.id); else setConversionOpen(true); }}><ArrowLeftRight size={15} /> Convert</button>}<button type="button" className="button-primary" disabled={!activeShelfSnip} onClick={() => activeShelfSnip && void copySnip(activeShelfSnip)}><Copy size={15} /> Copy clip</button><button type="button" ref={dockMoreRef} className="shelf-icon shelf-more" disabled={!activeShelfSnip} title="Clip actions" aria-label="Clip actions" aria-expanded={dockMenuOpen} onClick={() => setDockMenuOpen(open => !open)}><MoreHorizontal size={17} /></button><button type="button" className="button-text" onClick={() => { if (isNative) { void openDashboard(); } else if (surfaceMode === "shelf") { const libraryUrl = new URL(window.location.href); libraryUrl.searchParams.set("surface", "dashboard"); window.location.assign(libraryUrl.href); } else { setShelfOpen(false); librarySearchRef.current?.focus(); } }}>Dashboard <ArrowUpRight size={15} /></button></div>{dockMenuOpen && activeShelfSnip && <div ref={dockMenuRef} className="dock-action-menu" role="menu" aria-label="Clip actions"><button type="button" role="menuitem" onClick={() => { setRenameTargetId(activeShelfSnip.id); setRenameDraft(activeShelfSnip.title); setDockMenuOpen(false); }}><Pencil size={14} />Rename clip</button><button type="button" role="menuitem" onClick={() => { updateSnip(activeShelfSnip.id, { favorite: !activeShelfSnip.favorite }); setDockMenuOpen(false); }}><Heart size={14} fill={activeShelfSnip.favorite ? "currentColor" : "none"} />{activeShelfSnip.favorite ? "Remove favorite" : "Add to favorites"}</button><button type="button" role="menuitem" onClick={() => { setLabelTargetId(activeShelfSnip.id); setLabelDraft(""); setDockMenuOpen(false); }}><Tag size={14} />Add label</button><button type="button" role="menuitem" onClick={() => { setFolderForSnipId(activeShelfSnip.id); setCreatingFolder(true); setDockMenuOpen(false); }}><Plus size={14} />New folder for clip</button>{<button type="button" role="menuitem" onClick={() => { void openInline(activeShelfSnip.id); setDockMenuOpen(false); }}><Keyboard size={14} />Inline shortcut</button>}<FolderChoices className="dock-folder-browser" folders={folders} items={folderItems} current={activeShelfSnip.folder} onChoose={folder => { updateSnip(activeShelfSnip.id, { folder }); setDockMenuOpen(false); showToast(`Moved to ${folder}`); }} /><button type="button" role="menuitem" className="dock-menu-danger" onClick={() => { setDeleteTargetId(activeShelfSnip.id); setDockMenuOpen(false); }}><Trash2 size={15} />Delete clip</button></div>}</div></section></div>}
      {creatingFolder && <div className="folder-dialog-scrim" onMouseDown={() => closeFolderDialog()}><section className="folder-dialog" role="dialog" aria-modal="true" aria-labelledby="folder-dialog-title" onMouseDown={event => event.stopPropagation()}><div className="folder-dialog-top"><span className="folder-dialog-icon"><Folder size={19} /></span><button type="button" className="icon-button" aria-label="Close new folder" onClick={() => closeFolderDialog()}><X size={18} /></button></div><h2 id="folder-dialog-title">New folder</h2><p>Give your clips a place to live.</p><form onSubmit={event => { event.preventDefault(); addFolder(); }}><label htmlFor="folder-name">Folder name</label><input id="folder-name" autoFocus maxLength={48} value={newFolder} placeholder="e.g. Design inspiration" onChange={event => setNewFolder(event.target.value)} /><span className="folder-parent-label">Inside</span><FolderPicker label="Create folder inside" value={newFolderParent} items={folderItems} onChange={setNewFolderParent} className="folder-parent-picker" topLevel /><div className="folder-dialog-actions"><button type="button" className="button-secondary" onClick={() => closeFolderDialog()}>Cancel</button><button type="submit" className="button-primary" disabled={!newFolder.trim()}><Plus size={15} /> Create folder</button></div></form></section></div>}
      {renameFolderTarget && <div className="folder-dialog-scrim" onMouseDown={() => setRenameFolderTarget(null)}><section className="folder-dialog" role="dialog" aria-modal="true" aria-labelledby="rename-folder-title" onMouseDown={event => event.stopPropagation()}><div className="folder-dialog-top"><span className="folder-dialog-icon"><Folder size={19} /></span><button type="button" className="icon-button" aria-label="Close rename folder" onClick={() => setRenameFolderTarget(null)}><X size={18} /></button></div><h2 id="rename-folder-title">Rename folder</h2><p>{renameFolderTarget.path}</p><form onSubmit={event => { event.preventDefault(); void saveFolderRename(); }}><label htmlFor="rename-folder-name">Folder name</label><input id="rename-folder-name" autoFocus maxLength={48} value={renameFolderDraft} onChange={event => setRenameFolderDraft(event.target.value)} /><div className="folder-dialog-actions"><button type="button" className="button-secondary" onClick={() => setRenameFolderTarget(null)}>Cancel</button><button type="submit" className="button-primary" disabled={!renameFolderDraft.trim()}><Check size={15} /> Save name</button></div></form></section></div>}
      {inlineTarget && <div className="folder-dialog-scrim" onMouseDown={() => setInlineTargetId(null)}><section className="folder-dialog inline-dialog" role="dialog" aria-modal="true" aria-labelledby="inline-dialog-title" onMouseDown={event => event.stopPropagation()}><div className="folder-dialog-top"><span className="folder-dialog-icon"><Keyboard size={19} /></span><button type="button" className="icon-button" aria-label="Close inline shortcut" onClick={() => setInlineTargetId(null)}><X size={18} /></button></div><h2 id="inline-dialog-title">Inline shortcut</h2><p>Type this shortcut in an app, then press Space to insert the clips below.</p><form onSubmit={event => { event.preventDefault(); void saveInline(); }}><label htmlFor="inline-alias">Shortcut name</label><div className="inline-alias-input"><span>;</span><input id="inline-alias" autoFocus maxLength={32} value={inlineDraft} placeholder="e.g. intro" onChange={event => setInlineDraft(event.target.value.replace(/^;/, ""))} /></div><div className="inline-clip-order"><span className="detail-field-label">Clips to insert · in this order</span>{inlineIDsDraft.map((id, index) => { const clip = snips.find(item => item.id === id); return <div className="inline-clip-row" key={id}><span className="inline-clip-number">{index + 1}</span>{clip && <InlineClipThumb snip={clip} />}<span className="inline-clip-name">{clip?.title ?? "Saved clip"}<small>{clip?.type ?? "Clip"}{id === inlineTarget.id ? " · original" : ""}</small></span><button type="button" aria-label={`Move clip ${index + 1} up`} disabled={index === 0} onClick={() => setInlineIDsDraft(current => { const next = [...current]; [next[index - 1], next[index]] = [next[index], next[index - 1]]; return next; })}><ChevronUp size={15} /></button><button type="button" aria-label={`Move clip ${index + 1} down`} disabled={index === inlineIDsDraft.length - 1} onClick={() => setInlineIDsDraft(current => { const next = [...current]; [next[index], next[index + 1]] = [next[index + 1], next[index]]; return next; })}><ChevronDown size={15} /></button><button type="button" aria-label={`Remove clip ${index + 1} from shortcut`} disabled={id === inlineTarget.id} onClick={() => setInlineIDsDraft(current => current.filter(value => value !== id))}><X size={15} /></button></div>; })}{inlineIDsDraft.length < 5 && <InlineClipPicker snips={snips} excluded={inlineIDsDraft} label="Add another clip" onChoose={id => setInlineIDsDraft(current => [...current, id])} />}</div><div className="folder-dialog-actions">{inlineDraft && <button type="button" className="button-text" disabled={inlineSaving} onClick={() => { setInlineDraft(""); void removeInline(inlineTarget.id); setInlineTargetId(null); }}>Remove</button>}<button type="button" className="button-secondary" onClick={() => setInlineTargetId(null)}>Cancel</button><button type="submit" className="button-primary" disabled={inlineSaving || !/^[a-zA-Z0-9_-]{1,32}$/.test(inlineDraft)}><Check size={15} /> Save shortcut</button></div></form>{inlineIDsDraft.some(id => snips.find(item => item.id === id)?.type === "image") && <p className="inline-hint">Images paste through the clipboard. The target app must accept image paste.</p>}{!settings.inlineEnabled && <p className="inline-hint">Turn on inline shortcuts under Settings → Inline shortcuts to use it.</p>}</section></div>}
      {bulkLabelOpen && <div className="folder-dialog-scrim" onMouseDown={() => !bulkBusy && setBulkLabelOpen(false)}>
        <section className="folder-dialog label-dialog" role="dialog" aria-modal="true" aria-labelledby="bulk-label-title" onMouseDown={event => event.stopPropagation()}>
          <div className="folder-dialog-top"><span className="folder-dialog-icon"><Tag size={19} /></span><button type="button" className="icon-button" aria-label="Close label dialog" disabled={bulkBusy} onClick={() => setBulkLabelOpen(false)}><X size={18} /></button></div>
          <h2 id="bulk-label-title">Label selected clips</h2><p>Add one label to {selectedIds.size} selected clips.</p>
          <form onSubmit={event => { event.preventDefault(); void labelSelectedClips(); }}><label htmlFor="bulk-label">Label</label><input id="bulk-label" autoFocus maxLength={24} value={bulkLabelDraft} placeholder="e.g. To reuse" onChange={event => setBulkLabelDraft(event.target.value)} /><div className="folder-dialog-actions"><button type="button" className="button-secondary" disabled={bulkBusy} onClick={() => setBulkLabelOpen(false)}>Cancel</button><button type="submit" className="button-primary" disabled={bulkBusy || !bulkLabelDraft.trim()}><Tag size={15} /> Add label</button></div></form>
        </section>
      </div>}
      {bulkDeleteOpen && <div className="folder-dialog-scrim" onMouseDown={() => !bulkBusy && setBulkDeleteOpen(false)}>
        <section className="folder-dialog delete-dialog" role="dialog" aria-modal="true" aria-labelledby="bulk-delete-title" onMouseDown={event => event.stopPropagation()}>
          <div className="folder-dialog-top"><span className="folder-dialog-icon"><Trash2 size={19} /></span><button type="button" className="icon-button" aria-label="Close delete confirmation" disabled={bulkBusy} onClick={() => setBulkDeleteOpen(false)}><X size={18} /></button></div>
          <h2 id="bulk-delete-title">Delete {selectedIds.size} clips?</h2><p>These clips will be removed from your Dashboard and dock.</p><div className="folder-dialog-actions"><button type="button" className="button-secondary" disabled={bulkBusy} onClick={() => setBulkDeleteOpen(false)}>Cancel</button><button type="button" className="button-primary delete-confirm" disabled={bulkBusy} onClick={() => void deleteSelectedClips()}><Trash2 size={15} /> Delete clips</button></div>
        </section>
      </div>}
      {labelTarget && <div className="folder-dialog-scrim" onMouseDown={() => setLabelTargetId(null)}><section className="folder-dialog label-dialog" role="dialog" aria-modal="true" aria-labelledby="label-dialog-title" onMouseDown={event => event.stopPropagation()}><div className="folder-dialog-top"><span className="folder-dialog-icon"><Tag size={19} /></span><button type="button" className="icon-button" aria-label="Close label dialog" onClick={() => setLabelTargetId(null)}><X size={18} /></button></div><h2 id="label-dialog-title">Add a label</h2><p>{labelTarget.title}</p><form onSubmit={event => { event.preventDefault(); const label = labelDraft.trim(); if (!label) return; if (labelTarget.labels?.some(existing => existing.toLowerCase() === label.toLowerCase())) { showToast("That label is already on this clip"); return; } updateSnip(labelTarget.id, { labels: [...(labelTarget.labels ?? []), label] }); setLabelDraft(""); setLabelTargetId(null); showToast("Label added"); }}><label htmlFor="new-clip-label">Label</label><input id="new-clip-label" autoFocus maxLength={24} value={labelDraft} placeholder="e.g. To reuse" onChange={event => setLabelDraft(event.target.value)} /><div className="folder-dialog-actions"><button type="button" className="button-secondary" onClick={() => setLabelTargetId(null)}>Cancel</button><button type="submit" className="button-primary" disabled={!labelDraft.trim()}><Tag size={15} /> Add label</button></div></form></section></div>}
      {renameTarget && <div className="folder-dialog-scrim" onMouseDown={() => setRenameTargetId(null)}><section className="folder-dialog rename-dialog" role="dialog" aria-modal="true" aria-labelledby="rename-dialog-title" onMouseDown={event => event.stopPropagation()}><div className="folder-dialog-top"><span className="folder-dialog-icon"><Pencil size={19} /></span><button type="button" className="icon-button" aria-label="Close rename dialog" onClick={() => setRenameTargetId(null)}><X size={18} /></button></div><h2 id="rename-dialog-title">Rename clip</h2><p>Give this clip a name you can find later.</p><form onSubmit={event => { event.preventDefault(); void saveRename(); }}><label htmlFor="rename-clip-title">Clip name</label><input id="rename-clip-title" autoFocus maxLength={120} value={renameDraft} onChange={event => setRenameDraft(event.target.value)} /><div className="folder-dialog-actions"><button type="button" className="button-secondary" onClick={() => setRenameTargetId(null)}>Cancel</button><button type="submit" className="button-primary" disabled={!renameDraft.trim()}><Check size={15} /> Save name</button></div></form></section></div>}
      {moveTarget && <div className="folder-dialog-scrim" onMouseDown={() => setMoveTargetId(null)}><section className="folder-dialog move-dialog" role="dialog" aria-modal="true" aria-labelledby="move-dialog-title" onMouseDown={event => event.stopPropagation()}><div className="folder-dialog-top"><span className="folder-dialog-icon"><FolderInput size={19} /></span><button type="button" className="icon-button" aria-label="Close move dialog" onClick={() => setMoveTargetId(null)}><X size={18} /></button></div><h2 id="move-dialog-title">Move to folder</h2><p>{moveTarget.title}</p><FolderChoices className="move-folder-browser" folders={folders} items={folderItems} current={moveTarget.folder} onChoose={folder => { updateSnip(moveTarget.id, { folder }); setMoveTargetId(null); showToast(`Moved to ${folder}`); }} /><button type="button" className="detail-create-folder" onClick={() => { setFolderForSnipId(moveTarget.id); setMoveTargetId(null); setCreatingFolder(true); }}><Plus size={14} /> New folder</button></section></div>}
      {deleteTarget && <div className="folder-dialog-scrim" onMouseDown={() => setDeleteTargetId(null)}><section className="folder-dialog delete-dialog" role="dialog" aria-modal="true" aria-labelledby="delete-dialog-title" onMouseDown={event => event.stopPropagation()}><div className="folder-dialog-top"><span className="folder-dialog-icon"><Trash2 size={19} /></span><button type="button" className="icon-button" aria-label="Close delete confirmation" onClick={() => setDeleteTargetId(null)}><X size={18} /></button></div><h2 id="delete-dialog-title">Delete this clip?</h2><p>{deleteTarget.title} will be removed from your dashboard and dock.</p><div className="folder-dialog-actions"><button type="button" className="button-secondary" onClick={() => setDeleteTargetId(null)}>Cancel</button><button type="button" className="button-primary delete-confirm" onClick={() => void deleteClip()}><Trash2 size={15} /> Delete clip</button></div></section></div>}
      {conversionOpen && conversionTarget && <ConversionModal key={conversionTarget.id} snip={conversionTarget} onClose={closeConversion} onCopy={value => copyValue(value, "Converted result copied")} onCopyImage={copyQrImage} onComplete={nativeSurface === "shelf" ? closeConversion : undefined} />}
      {syncHistoryOpen && isNative && !localOnly && nativeSurface === "dashboard" && <SyncHistoryPanel ready={syncInfo.ready} running={syncBusy || Boolean(syncInfo.status?.running)} refreshKey={syncHistoryVersion} onClose={() => setSyncHistoryOpen(false)} onSync={() => void syncScope({}, "Library")} />}
      {toast && <div className={`toast toast-${toastTone}`} role="status">{toastTone === "error" ? <CloudOff size={16} /> : toastTone === "sync" ? <Cloud size={16} /> : <Check size={16} />}{toast}</div>}
    </div>
  );
}

function matchesQuery(snip: DemoSnip, query: string) {
  const q = query.trim().toLowerCase();
  return !q || [snip.title, snip.content, snip.source, snip.folder, snip.type, ...(snip.labels ?? [])].some(value => value.toLowerCase().includes(q));
}
