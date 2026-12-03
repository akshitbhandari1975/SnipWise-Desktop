# Agent UI preview

This is the React frontend for the Go agent's embedded WebView2 host. It has two surfaces: a floating quick dock and a full library. The development browser shows sample clips; the packaged Windows app reads the authenticated local agent bridge and persists organization changes.

```bash
bun install
bun run --cwd apps/agent-ui dev
```

- `/` previews the dock over the library.
- `/?surface=shelf` previews the dock alone, as it would appear in its own webview.
- `/?surface=library` previews the dashboard alone.
- Add `&theme=dark` or `?theme=dark` to start in the dark theme.

In the browser preview, `Ctrl+Shift+V` toggles the dock; `Escape` dismisses it; Up/Down selects a clip; Enter copies the selected clip; `Ctrl+K` focuses search. The packaged Windows app tries to register `Win+V`, then falls back to `Ctrl+Shift+V`; the UI displays the chord actually registered. Captured text, code, links, and colors appear from the local SQLite store. Copy restores through the native clipboard adapter. Folders, labels, pinning, favorites, and folder moves persist. The preview keeps its changes only in browser memory. QR conversion runs in TypeScript. Image capture and restore, source-app attribution, pagination, and macOS hosting remain open.

The stylesheet consumes shared theme tokens from `packages/design-system/tokens.css`. Instrument Serif and Bricolage Grotesque are bundled locally, and Tailwind CSS is available globally through Vite. The dashboard uses Lenis for smooth scrolling and native scrolling for reduced-motion users. The TypeScript converter registry powers the conversion panel. Local IPC messages are generated from `proto/snipwise/local/v1/library.proto`. The Go agent shows a content-free native notification after a guarded capture when its window is hidden.
