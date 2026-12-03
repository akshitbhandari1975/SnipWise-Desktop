# Local-first agent: Phase 1 status

`PROJECT.md` remains the architecture source of truth. This page records what
the first native backend slice actually does and what still gates a usable
`Win+V` replacement.

## Implemented

- The agent runs in the user's login session. The platform clipboard adapter
  uses `golang.design/x/clipboard` and watches UTF-8 text; Windows changes are
  event-driven. It forwards the library's password-manager `Sensitive` mark.
- Capture rejects sensitive and self-written events before inspecting content.
  It rejects empty, invalid UTF-8, and over-1 MiB text, coalesces bursts for
  150 ms, and deduplicates against the latest committed content hash, including
  after a restart. A failure to save never emits a success notification.
- `pkg/classify` maps MIME hints and narrow text patterns to the shared five
  snip types. Text, links, colors, and code are persisted locally. No image
  placeholder is written before image asset storage and WebP transcoding exist.
- The local read model is SQLite through `modernc.org/sqlite`, with WAL, FTS5,
  indexed recent/type/folder queries, pin/favorite/trash, and folder creation,
  renaming, and assignment. An insert and its FTS update are one SQLite
  statement/trigger transaction. The database lives in the user's private
  app-data directory. Nothing in this path calls the Snipwise server.
- The capture loop is owned by `app.Run` and drains a pending guarded capture
  during shutdown. The OS boundary remains in `agent/internal/platform/`.
- The app now owns a local restore action for a selected text, code, link, or
  color snip. It reads SQLite and writes through the session clipboard adapter,
  whose self-write marker prevents a duplicate capture. Deleted and image snips
  are rejected; image restore requires the real binary asset path.
- A Windows test host runs WebView2 in the login session with a tray menu and
  a global shortcut. It tries `Win+V`, then `Ctrl+Shift+V` if Windows reserves
  the first chord. Hiding and reopening the warm dock does not reload the page
  or query SQLite on the hotkey path.
- An ephemeral `127.0.0.1` bridge authenticates each API call with a random
  per-launch token injected into WebView2, validates the browser origin or
  referer, and uses generated protobuf Go/TypeScript contracts. The packaged
  React app displays real local clips, restores them, and persists folders,
  labels, pinning, favorites, and folder moves. A post-commit, content-free
  native event refreshes the visible UI promptly; a short poll is a recovery
  fallback until the planned WebSocket stream. Labels are local-only until their signed sync-op
  semantics are defined. The development browser preview still uses samples.
- A portable Windows ZIP is produced by `task bundle:windows` (or
  `bash scripts/package-windows.sh`) with the UI assets beside the native exe.

## Still required before claiming a Win+V replacement

1. Image capture with a real asset transaction, downscaling, and WebP output;
   file lists and richer MIME fidelity follow the product roadmap.
2. Measure offline hotkey-to-visible p95 under 100 ms on specified Windows
   hardware; verify focus return and shortcut registration across versions.
   Implement the corresponding macOS host. No database query or network
   request may enter the hotkey path.
3. Replace polling with authenticated WebSocket capture events and search
   pagination. Audit the bridge under concurrent clipboard bursts.
4. End-to-end platform tests against real password-manager marks, own writes,
   common target apps, scaling, and fast copy bursts on both operating systems.

The old `graphify-out/` report was generated from the deleted Tauri/Rust tree.
It was consulted for behavior concepts, then removed as a regenerable, ignored
artifact. `docs/firstplan_supaste.md` is an ignored historical planning file;
its product interactions remain references while its pre-implementation status
and early visual proposals have been superseded by `PROJECT.md` and the current
design system.
