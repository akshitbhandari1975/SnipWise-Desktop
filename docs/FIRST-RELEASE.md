# SnipWise 0.3.2 first draft

Test installer: `dist/installer/0.3.2/SnipWise-Setup-0.3.2-x64.exe`.
Shareable test ZIP: `dist/SnipWise-0.3.2-first-draft.zip`.

The animated island contains the original tray UI and features: conversion,
folder moves, native clip drag-out, copy/paste, labels, favorites, and inline
shortcuts. The existing light/dark themes work in the island tray. Account and
Google Drive UI are omitted; Nearby is disabled. New installs default inline
shortcuts to on without changing any safe-editor or capture guard.

The installer is unsigned at the Windows publisher level, as approved by the
owner for this beta. Its update manifest is signed with the existing Ed25519
key and verified against the installed app's pinned public key.

The island is now the only clipboard tray, opened by Ctrl+Shift+V, Pal
double-click, or the system-tray entry points. Copy feedback is exclusively
Pal speech when visible, otherwise one centered popup. Clipboard event
deduplication and bounded, reused accessibility checks address avoidable
delays; real editor/notification timing still needs owner testing.

Compact cards show Favorite beside Pin. The green drag cue stays on the card
instead of flashing with the native overlay. Available updates have persistent
Install update actions in Dashboard and the island tray, even after Later.

## Verification

- Project test suite passes with reduced concurrency after Windows memory
  pressure interrupted the first parallel run.
- Browser smoke test passes against the exact release bundle: conversion,
  inline dialog, folder moves, island drag routing, light/dark theme, no
  account/Nearby UI, and the Install update / Later dialog.
- Windows compile and local Inno Setup build pass.
- Update signature and final installer hash verify.
- Workflow YAML/Bash and PowerShell syntax checks pass.
- Owner's physical Windows install, real native drag targets, inline editor
  expansion, and restart/upgrade tests remain pending.

## Before future pushes can publish automatically

After owner testing, configure the private source repository:

1. Actions secret `SNIPWISE_RELEASE_TOKEN`: a fine-grained token restricted
   to the public DownloadSnipWise repository, with Contents read/write.
2. Actions secret `SNIPWISE_UPDATE_SIGNING_KEY`: the external Ed25519 private
   key file's existing base64 text. Enter it directly in GitHub, never chat.
3. Actions variable `SNIPWISE_BETA_RELEASE_ENABLED=true`.
4. Commit and push the workflow and application changes to `main`.

The workflow then builds `0.3.<run number + 2>` on each main push, validates it,
signs its update manifest, and publishes all four update assets. Authenticode
signing is optional for the approved beta; see AUTO-UPDATE.md for future
provider setup. Missing publication credentials cannot be replaced by the
private source repository's GITHUB_TOKEN because the download repository is
separate.

The 0.3.2 client checks at startup and every 30 minutes. A newly downloaded,
verified update opens a Dashboard dialog with Install update and Later.
Existing old apps without an updater still need one manual installation.
No public release or live GitHub setting was changed while preparing this
review bundle; the owner asked to test it first.
