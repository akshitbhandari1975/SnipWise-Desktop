# SnipWise product direction and test-build scope

This records the owner's requests from the product and backend discussion through
25 October 2026 (India time). It separates ideas from decisions so the test build
does not accidentally imply that an unbuilt feature is available.

## Product the owner wants

SnipWise should feel like a fast, memorable desktop companion rather than a
generic clipboard manager. The immediate value is reliable local capture,
search, folders, and conversion. The differentiator being pursued is private
cross-device recovery: a user can reinstall or use another device, sign in,
authorize their storage, unlock their vault with a recovery phrase, and see
their synced clips. The clipboard and hotkey path must continue to work offline.

The owner wants sync settings chosen by the user: manual **Sync now** or
automatic background sync, plus a deliberate **Sync entire library** action.
The latter must operate as a resumable upload with progress, not as one giant
file or a network operation on the capture path. Sync is opt-in. The user
should be able to see what is enabled, the last successful run, errors, and
which storage account is connected.

A mobile app should show the same encrypted personal library after login and
unlock. Whether mobile capture or edit ships in the first mobile version is
undecided; viewing and searching synced clips is the minimum asked for.

The owner also proposed a draggable pixel companion: it reacts to allowed
captures, can sit at either lower screen corner or hang from either upper
corner, and presents useful toast notifications and short messages. It must
follow the same Sensitive capture guard and never expose clip content in a
notification by default. Its appearance, motion, and notification frequency
remain product design choices.

For a public first draft, the desired demo is a short, clear path: capture a
clip on Windows, find or convert it instantly, choose sync, then recover it
on another device. A companion reaction can make the demo recognizable once
the core flow is dependable. Invite testers with an unsigned portable test
bundle and explicit setup instructions before making security or reliability
claims suitable for general release.

The first social post should show a 20–30 second screen recording: copy a
useful snippet, see the pal react, reopen the clip with the hotkey, file it in
a folder, start an encrypted sync, then restore it in a clean Windows profile.
The post can say: “I’m building SnipWise: a Windows clipboard companion that
keeps clips searchable and organized, with an optional pixel pal and encrypted
sync to your own Google Drive. I’m testing the first Windows draft now. Want
to try it when the public sign-in is ready?” Ask respondents which moment
they would actually use every day. Publish a real two-device restore demo
only after live Drive consent and recovery have passed hands-on testing.

## Cloud and identity decisions

- The owner asked about OneDrive personal cloud, including permissions, and
  whether direct Google sign-in can grant Drive access. OneDrive remains a
  considered provider, but `PROJECT.md` §8 and §14 reject it for v1 due to
  Microsoft app registration and consent complexity. Google Drive
  `appDataFolder` is the selected personal storage adapter. The first test
  draft had separate account login and Drive consent; the owner later asked
  for one direct Google browser sign-in that does both.
- Neon was chosen over Supabase for **managed Postgres only**. The connected
  Neon project is `SnipWise` in Singapore, with a `development` branch and the
  initial metadata schema applied. The owner elected to keep its PostgreSQL
  18 version; local Docker runs PostgreSQL 16. See `docs/NEON-SETUP.md`.
- SnipWise owns account login, sessions, device registration, and entitlements
  in its Go API. Neon Auth, Data API, Functions, and Object Storage were not
  selected. The server is a control plane and never receives clipboard ops,
  image bytes, vault keys, or Google access tokens.
- Captures remain local unless sync is explicitly enabled. Every cloud op is
  signed with Ed25519 and encrypted with XChaCha20-Poly1305 before the agent
  writes it directly to the user's storage. A 24-word recovery flow is
  required for safe reinstall and second-device enrollment; an account
  password alone cannot decrypt a vault.

## Intended user flow

1. Install and use SnipWise locally without an account.
2. Choose **Enable sync**, then **Continue with Google**. One browser consent
   signs in to SnipWise and connects Google Drive with only app data access.
   Set manual or automatic sync. Confirm the 24-word recovery phrase and store it
   separately; losing it can permanently lose encrypted cloud history.
4. Choose **Sync entire library** for existing clips or **Sync now** for queued
   changes. New eligible captures enter a durable local queue. Automatic mode
   uploads in the background when online; manual mode waits for a click.
5. On another device or after reinstall, sign in, authorize the **same**
   Google account, enter the recovery phrase, register the device, and pull
   the encrypted library. Device authorization and the trusted signing-key
   roster must be verified; Drive contents alone cannot authorize a device.
6. If the network or SnipWise API is unavailable, local capture and search
   continue. Queued sync resumes without duplicating or losing committed ops.

## Test gates before saying the flow works

- Two fresh profiles sign in and converge on text, folders, labels, pinned
  state, tombstones, and images; a long-offline device catches up.
- Manual mode makes no background upload. Automatic mode never blocks
  capture or the hotkey. Entire-library upload can resume after interruption.
- A user can restore after deleting the local app data, using only their
  account, Drive authorization, and recovery phrase.
- Password-manager Sensitive data is never stored or uploaded. No content or
  tokens appear in logs, API tables, or notification text.
- Tampered, replayed, missing, or rolled-back remote objects fail closed with
  a user-visible error. Unknown or revoked devices cannot inject ops.
- Validate real Drive consent, expired tokens, delayed listing, duplicate
  names, disconnect/reconnect, rate limits, and bundle launch on Windows.

## Current Windows test draft

The owner expanded the first test draft to include Windows login, Google
Drive sync, and the pixel companion. The Windows build includes local account
login backed by the SnipWise Neon development database, signed device
enrollment, the recovery-word vault, manual or automatic sync, a whole-folder
sync action, and a corner-snapping pixel pal that reacts to guarded captures.
The owner supplied a Google OAuth Desktop client ID for this build. The local
two-device encrypted-storage flow and Neon account API have passed automated
tests. Live Google consent, real Drive upload, and the Windows UI still need
hands-on testing. The API is local to the owner's machine for this draft, so
other testers cannot sign in from their own PCs yet.

The mobile viewer, paid managed storage, polished launch video, and public
HTTPS API are later work. The release notes must state which test gates passed
and which still require real-device checks.

## Direct Google login revision

The initial Windows test exposed a Neon branch mismatch: the saved local API
connection pointed at the default branch, while account tables lived on
`development`. The launcher config was corrected to `development` and the
local API reported ready. The owner asked for a browser login instead of
manually entering email and password, and suggested Neon Better Auth as a
possible route.

We kept the existing Go account service for this draft. The Google Desktop
OAuth flow now requests `openid`, `email`, and `drive.appdata` together. The
agent sends a Google ID token to the Go API to establish a SnipWise session;
the Drive refresh token remains in Windows Credential Manager. Google
identity is keyed by its stable subject. An existing password vault can be
linked only with a recovery-key signature, never by matching email alone.
New vaults still need their 24 recovery words before cloud sync can work.
Neon Managed Better Auth remains an option for a future public API and mobile
release; it would not by itself eliminate Google's Drive consent or the
vault recovery requirement.
