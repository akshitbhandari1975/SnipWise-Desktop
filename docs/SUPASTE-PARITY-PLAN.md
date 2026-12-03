# Snipwise — Supaste-parity feature plan (Windows)

> **Current drag status (2026-10-25):** Text-like clips drag as browser drags.
> Images drag through a native handle window placed over the preview, which
> runs the OLE source below with a real `.png` file; verified with real mouse
> drags into Edge and Explorer. The dock also pastes into the previous app on
> Enter or double-click. See `PROJECT.md` §14 row 25.

**Status:** Active plan, owner-approved build order, 2026-10-18.
**Kind:** feature-level engineering plan under `PROJECT.md` and
`docs/PRODUCT-ENGINEERING-PLAN.md`. Supersedes only the *interaction-map rows* it
implements in `docs/firstplan_supaste.md` (that file remains a Git-ignored historical
reference; Supaste remains a functional reference, not a design to clone).

Owner-approved build order (2026-10-18):

1. **D — Drag & drop quick access, images first** (working browser drag restored; native OLE pending a real app test)
2. **A — Find by app or type** (source-app capture end-to-end)
3. **C — Custom categories** (finish folders as the category model)
4. **W — Win+V integrations** (proposal, onboarding import needs owner sign-off)
5. **I — Inline shortcuts** (**deferred**; see §6)

---

## 0. Where this stands (verified 2026-10-18)

| Fact | Location |
|---|---|
| Capture pipeline + 4 guards, debounce 150 ms, image path ≤1568 px | `agent/internal/clipboard/capture.go` |
| Source app is **not captured**; UI `SourceBadge` + "filter by source app" are placeholders (`source:"Clipboard"`) | `agent/internal/platform/clipboard/` (absent), `apps/agent-ui/src/native.ts:77` |
| Store v4: `snips`, `folders`, `snip_labels`, `snip_assets`, `local_settings` — no source column | `agent/internal/store/schema.go` |
| Folder ops: create/move routed; store `RenameFolder` exists but **unrouted**; no delete | `agent/internal/store/folders.go`, `agent/internal/ipc/server.go` |
| Drag today: HTML5 card drag in dock and dashboard; native OLE endpoint remains unused. | `apps/agent-ui/src/App.tsx` `SnipCard`, `agent/internal/platform/desktop/ole_drag_windows.go` |
| Hotkey fallback order `Win+V → Ctrl+Shift+V` via `RegisterHotKey` on the dock message thread; no hooks | `agent/internal/platform/desktop/desktop_windows.go:809-837` |
| `pkg/op` exists, tested, **unused by the agent persist layer**; field mask 7/8 slots used | `pkg/op/op.go:119-127` |

WebView2 constraint (researched 2026-10-18): WebView2 has no built-in content
drag-out to the OS (tracked upstream; on Runtime 144 host-driven COM drags work).
Chosen approach: **host-initiated OLE drag source** (`DoDragDrop` on the
originating dock or dashboard window thread) with our own `IDataObject` — the pattern confirmed working by
real-world use (WebView2Feedback #2313 host-side `DoDragDrop`; #9187/#10576
community testing of COM in/out paths, 2025-12 → 2026-02).

---

## 1. Phase D — drag & drop quick access (images first; earlier OLE design is inactive)

> **Revised 2026-10-18 after the owner's first test run.** The separate grip
> icon is gone by owner decision: *every card drag is the native drag-out*.
> Pointer-down on a card body (not on its buttons) + movement or the browser's
> drag-start event requests the OLE drag; the WebView2 web drag is suppressed on native surfaces and the old
> HTML5 fallbacks remain for non-native previews. The shell drag-image
> manager owns the visual, matching the reference apps: a scaled thumbnail
> (images) or content chip (text/code/link/color) with a green copy badge,
> hot spot over the badge — `IDragSourceHelper::InitializeFromBitmap`
> (SHDRAGIMAGE) on our `IDataObject` (`SetData` accepted; the shell's own
> formats ride along and the format enumeration reflects them). The earlier
> failed grip behavior was: a separate icon that duplicated the hover drag
> and the HTML5 image path that delivered text instead of pixels into picky
> targets.

### 1.1 What must be true

Drag any card out of the quick shelf or dashboard into a **real OS target**
(Explorer, Word, Photoshop/GIMP, Chrome, Slack, VS Code) and the target receives:
for images a *file* (PNG), the raw PNG stream, and a bitmap; for text/code/colors a
Unicode string; for links a string plus a URL format. Drops never modify or consume
the snip. No capture-guard behavior changes.

### 1.2 Formats payload (Windows)

| Snip type | Formats (RegisterClipboardFormat where custom) |
|---|---|
| Image | registered `"PNG"` (raw PNG bytes), `CF_DIBV5` (32bpp BGRA with alpha masks), `CF_DIB` (32bpp BGRA, top-down), `CF_HDROP` (temp `.png`) |
| Text / code | `CF_UNICODETEXT` |
| Link | `CF_UNICODETEXT` + `"UniformResourceLocator"` (CFSTR_INETURLA) |
| Color | `CF_UNICODETEXT` (canonical hex) |

Effects allowed: Copy only. Drag image/cursors: OLE defaults.

### 1.3 Mechanism (all OS calls behind `platform/`)

1. **Trigger UX.** No separate grip. On native surfaces the card body itself is
   the drag source: pointerdown (excluding buttons, links, inputs and the action
   menu) arms the gesture, a > 6 px move starts the OLE drag once, and
   `mousedown` is suppressed so WebView2 never starts its own web drag.
   Non-native previews keep HTML5 `draggable` for internal folder moves.
2. **Gesture → IPC.** pointerdown on the card body + movement > 6 px →
   `POST /v1/snips/{id}/drag` (implemented instead of `POST /v1/drag/start`; the
   `{id}/drag` literal beats the `{id}/{action}` wildcard under Go 1.22 mux
   precedence). The response is 202 Accepted; the native side takes over the
   mouse.
3. **Native handoff.** IPC handler loads the payload from the store (asset bytes
   via the existing image-asset read path; content text otherwise), builds
   `platform.DragPayload`, and posts it to the dock message-loop thread
   (`WM_APP`+0x11 `wmSnipDrag`, next to `WM_REBINDHOTKEY`, `desktop_windows.go`).
   That thread (already `LockOSThread` + `GetMessageW` pump) initializes COM STA
   on first use, allocates the temp file, and calls `DoDragDrop` — standard shell
   drag loop tracks the mouse until the user releases.
4. **COM objects.** Hand-rolled in `platform/desktop/ole_drag_windows.go` on the
   `x/sys/windows` lazy-proc pattern of `sequence_windows.go` (no new dependency,
   CGO-free): minimal `IDataObject` (`GetData`, `GetDataHere`=E_NOTIMPL,
   `QueryGetData`, `EnumFormatEtc`, `QueryInterface`/`AddRef`/`Release`;
   `SetData` accepts the shell drag-image manager's formats and stores them),
   `IEnumFORMATETC`, `IDropSource`. Callbacks resolve their drag state from the
   COM object's own owner, not from any global, so `SetData` can run while the
   drag is still being prepared.
5. **Cleanup.** Temp drop file lives in `%TEMP%\SnipWise-drag` (deviation from
   the data-dir plan above: same user-profile privacy boundary, and the shorter
   path keeps `CF_HDROP` compact; see the status note). Each drag start unlinks
   the previous drop file — a failed remove is ignored because an earlier target
   may still hold the handle — and the hotkey-thread teardown removes the last
   one as the agent exits. Nothing content-bearing is logged; the temp file
   path contains no content.
6. **Fallbacks.** Non-Windows: interface returns "not implemented" and the UI keeps
   today's HTML5 behavior. If `DoDragDrop` fails on a given runtime, UI shows a
   quiet "hold Shift to stage for paste" hint — the existing stage-and-paste path
   (`App.tsx` `startDrag`, image branch) remains available and is the documented
   fallback, never the headline.

### 1.4 Acceptance (manual test matrix)

Windows 11 × WebView2 evergreen runtime: Chrome (page or file field), Explorer
(desktop + folder — produces/copy the `.png`), Word (image object), VS Code,
Photoshop, Slack. Verify: drop into overlapping windows (mouse never leaves our
window), drop onto another monitor, DPI scaling 100/150/200 %, drag *cancel*
(Esc) leaves clipboard untouched (self-write guard unaffected — we never write the
clipboard), repeated drags don't leak temp files. `Enter` copy path unaffected.

Out of scope this phase: file-list snips (PROJECT.md §2.1 keeps them later), rich
text fidelity, macOS (`NSDraggingSession` own milestone, same interface).

---

## 2. Phase A — find by app or type

Type filters already exist. Source-app attribution is the missing half.

1. **`agent/internal/platform/foreground/`** (new, interface-visible): at capture
   time the clipboard adapter emits the event; a companion call resolves the
   foreground window owner (`GetForegroundWindow` → `GetWindowThreadProcessId` →
   `QueryFullProcessImageNameW` → display name). Name only: no window title, no
   content. Best-effort with a measured non-blocking budget (< 5 ms, soft timeout
   ~15 ms); failure yields empty source, never blocks the capture path.
2. **Store v5.** `snips.source_app TEXT NOT NULL DEFAULT ''`; update INSERT/SELECT
   paths in `store/snips.go`; keep FTS unchanged.
3. **Op schema.** Append `FieldSourceApp` as the 8th field (exactly fills the
   `uint8` presence mask — after it, mask widening with a format bump is required;
   that is a separate decision). Canonical wire stays v1-compatible because the
   decoder is field-mask driven; `sameValue` gets a string arm;
   `snipmodel.Snip` + `State.Snips()` + `applyOrderIndependent` follow.
4. **IPC/proto.** `LocalSnip.source_app` in
   `proto/snipwise/local/v1/library.proto` (+ regen `gen/go`, api-client) and the
   snapshot/label mapping.
5. **UI.** Real values replace the placeholder: `SourceBadge` becomes app name +
   bundled logo (`virtual:source-logos` already exists); dashboard filter list is
   built from the library instead of demo data; dock cards show compact source
   chips. `demo.ts` demo sources remain demo-only.
6. **Trust note.** Source-app name is device-local metadata. Under E2EE, server
   sync (future) sees only ciphertext — consistent with §14.4 #8. This same field
   is the raw material for **per-app exclusions** (paid-v1 gate §2 in the product
   plan), which is why it goes in before capture-pause UI.

### 2.1 Acceptance

Copy in Chrome → badge "Chrome" in dock and dashboard, filter by Chrome shows only
those; copy from Explorer → "Explorer"; restart preserves it; a snip captured while
the foreground app cannot be resolved shows no source rather than a wrong source;
performance: capture→toast latency unchanged (no added synchronous wait beyond the
soft timeout).

---

## 3. Phase C — custom categories = folders, finished

Folders are the category model (naming: UI may label them "categories" only if the
owner approves — otherwise stay "folders"). Supaste's category feel without a new
synced entity:

1. Route `rename` and `delete` for folders (store `RenameFolder` exists; delete =
   tombstone + move-free: members get `folder_id = ''` in one transaction).
2. Folder create/rename dialogs reachable from the dock (currently dashboard-only).
3. Board view (Supaste v1.3's Board) = optional later polish; List/Card already
   exist. Not a schema change.
4. `snip_labels` stay cross-cutting tags (max 24 chars, unchanged).

Out of scope until the op schema gains folder-entity ops: syncing folder structure
(affects `pkg/op` kinds — separate design decision, §14-worthy).

---

## 4. Phase W — Win+V coexistence & integration (proposal)

Documented Windows facts (Win10 1809+; `Windows.ApplicationModel.DataTransfer`):
history ~25 items, API `GetHistoryItemsAsync`, `SetHistoryItemAsContent`,
`ClearHistory`, `DeleteHistoryItemFromHistory`-style `DeleteHistoryItemAsync`,
`IsHistoryEnabled`, `IsRoamingEnabled`, `HistoryChanged`; OS already excludes
sensitive-marked apps from its history and caps items at 4 MB.

| Integration | Design | Status |
|---|---|---|
| First-run import of existing Win+V history | One-shot local snapshot at onboarding via the documented WinRT surface (PowerShell 5.1 ships Windows + Raymond Chen's pattern; runs in a child process **once**, never on the hotkey path). Items flow through the same guards/classifiers as normal capture. Sensitive-marked items are already excluded by the OS. | **Needs owner approval before build** |
| Cloud-roaming privacy advisory | Detect `IsRoamingEnabled`; if on, one-time explainer + deep link `ms-settings:clipboard` ("Windows is syncing your history to your Microsoft account — Snipwise keeps everything local"). No settings changed silently. | Build with import |
| History-state awareness | If OS history is enabled, the settings page may note that both systems will keep copies; user choice, no force. | Build with import |
| Win+V chord | Keep `RegisterHotKey` attempt order (Win+V → Ctrl+Shift+V → tray). No hooks, no settings changes — per the beta avoid-list. | Already the behavior |
| Parity items Win+V lacks | Search, unlimited local history, categories, source-app filters (Phases A/C); sequential-paste ergonomics and paste-as-plain-text are quick wins queued behind D/A. | Fast follow |

Gate: import must be idempotent (dedupe by content hash = already the model),
must respect a "cancel" affordance, and must never run during an active hotkey
popup.

---

## 5. Quick wins queued after D/A (Supaste updates parity)

1. **Paste-as-plain-text action** — copy a clip's raw stored content as one flat
   string (`converter`-free copy route; today no such path exists).
2. **Sequential paste** — `Ctrl+↓` in the dock locates the next clip in history:
   copy it and advance, matching Supaste's one-by-one flow; pure keyboard, no
   hooks.
3. **Click behavior setting** — dock click = copy (current) vs copy+auto-paste
   (`SendInput` Ctrl+V; only when window focus hand-off is safe; opt-in).

---

## 6. Phase I — inline shortcuts (`;trigger`): Windows test implementation

The owner approved `docs/INLINE-SHORTCUTS-DESIGN.md` on 2026-10-26. The
Windows test build implements an opt-in, device-local Space-boundary path.
Tab/Enter, one-step Undo across apps, and live secure-field checks remain
release validation items; the prototype must not be advertised as universal
text expansion. `PROJECT.md` §14 row 32 records the exception below.

This requires a `WH_KEYBOARD_LL` hook + `SendInput` substitution. The product
plan's avoid-list now contains the owner's narrow inline-shortcut exception;
a global keystroke surface remains the highest-trust feature in the app.

Deferral record (2026-10-18, owner-approved *design-first*): before any code,
produce `docs/INLINE-SHORTCUTS-DESIGN.md` covering: hook lifecycle and kill
switch; UIA-based secure-field detection (password controls, `ES_PASSWORD`,
browser `<input type=password>`); encrypted-desktop (UAC) abstention; complete
alias-boundary (`;word` + word boundary) replace dance with a single undo;
per-app exclusion list; zero keystroke logging; false-positive budget; macOS
Accessibility permission plan. Valve: owner sign-off amends the avoid-list and
PROJECT.md §14 in the same change as the first line of hook code.

Supaste sells this as a headline; our honest interim substitute is the dock's
type-to-filter + Enter paste (`<100 ms`), which already answers most "type
snippet name" moments without a hook.

---

## 7. B2B SaaS ladder (server-visible meters only)

Ordered so every step is enforceable under E2EE (PROJECT.md §9.1):

| Step | Feature | Why it's B2B revenue |
|---|---|---|
| 1 | Source-app capture (Phase A) | Retrieval value + prerequisite for DLP controls |
| 2 | Pause + per-app exclusions UI | Paid-v1 gate §2 in `PRODUCT-ENGINEERING-PLAN.md` |
| 3 | Device count + retention (server meters) | Already the §9.1 enforced pairing |
| 4 | Signed `.msi` + update channel; Intune/SCCM notes | Debian-silent install story for IT admin |
| 5 | Teams shared vaults (phase 7, design-partner) | 5–10× consumer ARPU; publish-to-vault, never auto-share |
| 6 | Client-signed audit events for explicit publish/share moments | Compliance angle, phase 7 |

Anti-goals remain: no server data path, no byte metering claims on BYO storage,
no auto team sharing of captured history.

---

## 8. Build gates for every phase here

- `task test` and `task lint` pass before commit.
- OS calls only behind `agent/internal/platform/` (`PROJECT.md` §4.6).
- Guards in §4.4 never weaken; drag-out never touches the clipboard.
- No server data path introduced (PROJECT.md §4.2).
- Any `pkg/op` change is append-only at the field level and documented.
- Manual target-app matrix results recorded in this file's phase section when
  each phase completes.

## 9. References

- Supaste homepage & updates pages (feature inventory): https://www.supaste.com/ , https://www.supaste.com/updates
- WinRT clipboard history APIs: https://learn.microsoft.com/en-us/uwp/api/windows.applicationmodel.datatransfer.clipboard.gethistoryitemsasync ; Old New Thing 2023-03-02/03 enumeration writeups
- WebView2 drag-out tracking: MicrosoftEdge/WebView2Feedback #2313 (host `DoDragDrop` workaround), microsoft-ui-xaml #10576 + castorix 2026-02 tests (COM in/out works on Runtime 144), iain-fraser's in-page polyfill (unneeded for host-side path)
