# Windows notch tray

The owner's video correction replaces the first floating status pill. One
native window now sits against the primary monitor work-area top edge and
changes size instead of opening the ordinary Quick dock below a separate pill.

- Idle: a small black edge, five DIPs high, with no clip content.
- Hover: a small reveal with the clipboard mark and SnipWise name.
- Click: the same shape widens and expands down into a dedicated black tray.
- Search, category, folder, and pin filters work on the local clip library.
  The horizontal card row scrolls independently of the window.
- Single-click a card to expand its preview below the row. Close the preview
  to return to the compact rectangle. Copy and Pin act on that clip.
- Double-click a card or press Enter to use the existing paste-on-pick setting
  and guarded clipboard restore. Opening the tray records the previous app.
- Escape, the collapse button, or focus moving to another app retracts the
  shape. Moving the pointer away from a hover reveal hides it back to the edge.
- The Windows tray menu can hide or restore the island for the current session.

The native window has concave top shoulders and rounded lower corners. Its
region matches the visible outline so clipped corners do not intercept
clicks. Expansion takes about 240 ms with easing; the system reduced-motion
preference removes this animation. Size is bounded by the monitor work area,
and the window is suppressed on protected desktops and full-screen coverage.
The expanded tray is tracked independently from Dashboard and Quick dock for
capture notification visibility.

The dedicated `surface=island` React UI uses the same authenticated local
bridge, store, search snapshot, image assets, and clipboard actions as the
other views. Idle and hover display no clip content; the library refreshes
while expanded. The ordinary hotkey Quick dock keeps its existing behavior.
No cloud or nearby discovery request is introduced by opening the notch.

Validation includes tests for geometry bounds at different DPI scales,
independent expanded visibility, and authenticated/whitelisted island
controls. A browser check with isolated fixture clips covers opening, search,
type filters, preview expansion, copy, Escape, and containment at narrow
widths. It does not validate Windows input or native animation timing. The
Windows computer-use helper failed with a workspace-path error during this
session, so physical hover, focus return, multi-monitor, and animation checks
remain necessary on the local Windows build.

The local 0.2.5 installer includes this tray plus the earlier nearby-sharing
beta. It is unsigned and is not published as an automatic update.

## First-release revision, 0.3.0

The owner's final scope replaces the reduced island-only cards with the
original App/Quick dock components and theme tokens. The island retains its
edge/hover/morph animation and owns its WebView, but uses the same conversion,
folder moves, clip actions, inline-shortcut dialogs, native drag handles, and
copy/paste logic as the old tray. Source window routing uses `island` for
conversion events and drag ownership. The tray expands from 326 to 620 DIPs
for dialogs/conversion, bounded by the work area. Both light and dark tray
themes use the existing settings and have passed fixture browser checks.

The local first-release installer is `dist/installer/0.3.0/`. Account/Drive
and Nearby controls are excluded from this draft. See `AUTO-UPDATE.md` for
signed-manifest updates and the remaining GitHub publication setup.

## Single-tray revision, 0.3.1

The standalone Quick dock WebView is retired. Ctrl+Shift+V (the preferred
automatic binding), Pal double-click, the Windows tray icon/menu and legacy
shelf actions all open the island. Custom shortcut bindings are preserved.
Hiding the island leaves the agent and hotkey alive; opening through another
entry point restores it. Dashboard remains a separate window.

Capture refreshes only refresh cards. They no longer trigger an additional
Saved island or a separate Pal bounce. Visible Pal speaks the generic notice;
with Pal hidden, one non-activating notice appears in the active monitor's
center. Repeated listener/recovery events are deduplicated after the sensitive
guard, without suppressing a new Copy sequence.

Inline shortcuts reuse their accessibility client, not any target element or
safety verdict. Fresh checks retain all existing protections. Connection and
transaction timeouts are 200 ms; a verification over 500 ms is skipped instead
of pasting late. Unsupported/slow providers can still decline an expansion.
Real Windows input and end-to-end latency remain owner checks.
