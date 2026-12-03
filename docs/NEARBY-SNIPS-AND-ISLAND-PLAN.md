# Nearby Snips and top-center activity pill — proposal

Status: 2026-11-03. The first native Windows island is implemented; nearby
sharing now has an experimental Windows implementation described in
`NEARBY-SHARING.md`; the remaining island controls below are proposals. Keep the current Windows updater and basic clipboard experience stable
before adding either surface.

## Nearby Snips

**User promise:** choose a saved snip, choose a nearby SnipWise device, and send
it directly. The first release supports two Windows computers on the same
local network; Windows-to-macOS follows using the same protocol. No account,
Internet connection, Google Drive, or SnipWise server is needed for a local
transfer. This is a one-time copy to another person, not automatic sync or a
shared folder.

1. The receiver chooses **Receive nearby**. SnipWise advertises a generic receiver name for two minutes. Closing the panel stops advertising.
2. The sender chooses **Share nearby** from one saved clip. The picker shows
   available devices, then both screens display the same short verification
   phrase. Both people confirm it before content is sent. A remembered device
   can be a later convenience, after key rotation and unpairing are designed.
3. The receiver sees the snip type and size, then chooses
   **Accept** or **Decline**. Content stays hidden until acceptance. A received
   snip is saved to local history; it is never pasted,
   copied to the clipboard, or synced to Drive automatically.

**Resolved for the owner-requested one-time transfer (row 51):** `PROJECT.md` §14 row 16 requires a
revocation path for sharing to another person. A direct copy cannot be
recalled after the receiver saves it. The implemented flow labels the copy as irreversible and permits cancellation
before local commit. Row 16 records this exception; revocable shared-vault
access remains a separate design. Do not imply that deleting
the sender's snip deletes the receiver's copy.

The initial discovery proposal was DNS-SD/mDNS. The implemented beta uses a
small protobuf multicast query/reply protocol with a manual-address fallback
and a short-lived direct connection for bytes, as documented in `NEARBY-SHARING.md`.
Discovery broadcasts no clip title or content. A versioned Go transfer
protocol uses ephemeral X25519 agreement, a transcript-bound human-verified
short phrase, and XChaCha20-Poly1305 authenticated encryption. Use reviewed
cryptographic primitives already available to the agent; do not design a
custom cipher or treat discovery names as authentication. Keep discovery and
socket OS calls behind `agent/internal/platform/`, and keep transfer framing,
limits, and validation in a cross-platform Go package. There is no new data
path through the API server.

Limit the first transfer to one stored text, code, link, color, or image snip
and a bounded payload (proposed 10 MiB). Reject unsupported types, malformed
frames, oversized images, timeouts, replayed session IDs, and replayed records within a session.
Never accept executable file paths or let a remote device set a local folder
or auto-run an action. The existing `Sensitive` capture guard stays intact:
only a user-selected snip already saved locally can enter this flow. Show no
clip content in network discovery, native notifications, or logs.

**Compatibility and gates:** verify discovery and transfer on two actual
Windows machines, including no Internet, receiver decline, interrupted
transfer, mismatched phrase, guest Wi-Fi isolation, Windows Firewall prompts,
restart, and duplicate send. Some networks block local discovery or peer
traffic; show a clear unavailable state rather than promising universal
nearby reach. Windows-to-macOS requires its own real-device test and macOS
local-network permission handling. Apple's [Bonjour guidance](https://developer.apple.com/bonjour/)
describes local service discovery, and its [local-network privacy note](https://developer.apple.com/documentation/technotes/tn3179-understanding-local-network-privacy)
describes macOS permission behavior.

Windows Share Sheet integration could be a separate convenience for sending
content to other apps. It is not the core SnipWise-to-SnipWise protocol: an
unpackaged desktop app can send to the Share Sheet, while receiving as a
Windows Share Target requires package identity. See [Microsoft's Windows app
communication guidance](https://learn.microsoft.com/en-us/windows/apps/develop/communication/).

## Top-center activity pill

**User promise:** a small, optional SnipWise pill at the top center of a
selected monitor, inspired by the supplied notch screenshot. It provides a
quiet glance at app activity and expands only when clicked. Call it the
SnipWise activity pill in product UI. It is a desktop window, not a system
notch or a replacement for Windows notifications.

- Collapsed: SnipWise mark or pal expression, plus a brief status glyph.
  Default text is content-free: e.g. `Saved`, `Sending`, `Update ready`.
- Expanded: recent action, optional last-snip preview, quick access to dock,
  transfer acceptance/progress, and updater status. Clip previews are hidden
  by default and never appear while the screen is locked or in a protected
  desktop. A privacy setting can keep them hidden permanently.
- Controls: on/off, monitor, pause while a full-screen app runs, and reduced
  motion. Keep the pill clear of the existing dock, pixel pal, taskbar, and
  macOS menu bar/notch. It must not steal keyboard focus when collapsed.
- Native window creation, positioning, focus, full-screen detection, and
  screen state checks belong behind `agent/internal/platform/`. React renders
  the content through the existing authenticated local UI bridge. No network
  call or window animation runs on the hotkey or capture path.

The first Windows implementation has an idle/Saved pill, click-to-open Quick
dock, and a tray session visibility toggle. Update status, persistent preferences,
monitor selection, and the expanded preview remain future work. Then use it for nearby transfer status after the transfer protocol is
proven. Test multiple monitors, DPI changes, taskbar positions, full-screen
apps, screen sharing, reduced motion, and focus return. On macOS, place it
below or beside the menu bar/notch rather than over OS-owned controls.

## Order of work

1. Stabilize the inline shortcut dialog and current updater release.
2. Prototype the optional activity pill with existing local events.
3. Build and test the direct Windows-to-Windows transfer protocol and UI.
4. Add Windows-to-macOS compatibility after the macOS agent and permissions
   are validated.

The plan leaves personal Drive sync, team vaults, and the server control plane
unchanged. A later Internet or cross-network share needs a separate design
for recipient identity, encrypted storage, expiry, and revocation.

## Requested Windows, Linux, and Android direction

The owner clarified that the target experience is a shared personal clip
library across Windows, Linux, and Android through the user's Google Drive.
The Windows island is a desktop entry point for that library. The owner
corrected the first click behavior with a video: row 52 now implements a
dedicated expanding notch tray, described in `ISLAND-TRAY.md`.

Future Linux and Android clients must read and write the same versioned,
signed, encrypted ops and assets rather than create a second sync format.
Drive remains personal storage shared by one user's enrolled devices. Add
platform-specific capture, secure storage, permissions, and UI adapters;
validate Android clipboard capture behavior and Linux desktop compatibility
before promising automatic capture on those platforms. This build implements
only the Windows island. It does not introduce a Linux desktop host or Android
client. Nearby sharing remains a separate proposed feature.
