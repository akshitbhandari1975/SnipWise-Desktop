# Windows first-release updates

The first public-draft candidate is **0.3.2**. It is local-only: account sign-in,
Google Drive sync, and Nearby sharing are absent from the UI and the Nearby
service is disabled in release builds. New installations enable inline
shortcuts; an existing user's explicit disabled setting is preserved.

The owner approved unsigned Windows installers for this draft on 2026-11-03.
Windows may warn because an Authenticode publisher certificate is not yet
configured. The application's **Ed25519 update-manifest signature remains
mandatory**. A public GitHub account or an installer checksum alone cannot
forge an accepted update.

## What users receive

Install the first release manually. Older app copies without an updater
cannot acquire one automatically. The app keeps history outside its install
folder, so later per-user installers preserve it.

The updater checks the public `AkshitBhandariCodes/DownloadSnipWise` Releases
feed at startup and every 30 minutes. It selects the highest newer
`beta-X.Y.Z` version, verifies the manifest signature/version/name/size/hash,
and stages the installer privately. It opens the Dashboard with an
**Install update / Later** dialog after staging a new version. Install checks
the staged bytes again and uses the clean shutdown/install/relaunch path.
Later defers that version's dialog; a new version prompts again. Persistent
**Install update** buttons remain in Dashboard and the island tray after Later.
The island loads staged status when opened and receives availability events. Normal tray
Quit also installs a staged update. Offline capture works independently.
Previously built 0.2.x clients retain their old polling interval until updated.

## Push-to-main CI

`.github/workflows/windows-beta-release.yml` runs tests and lint on Windows,
builds the bundle and installer, signs and verifies the exact final update
bytes, smoke-tests a clean per-user install, and publishes the four assets
into the separate public download repository. Versions are
`0.3.<workflow run number + 2>` so the first CI release is newer than the
manual 0.3.2 candidate.

Configure these two Actions secrets in the **private source repository**:

| Secret | Value |
|---|---|
| `SNIPWISE_RELEASE_TOKEN` | Fine-grained GitHub token restricted to `DownloadSnipWise`, with Contents read/write permission. |
| `SNIPWISE_UPDATE_SIGNING_KEY` | The existing base64 Ed25519 private key from the owner's external key file. Enter it directly into GitHub Actions secrets; never commit it or send it in chat. |

After testing this installer, set the source repository's Actions variable
`SNIPWISE_BETA_RELEASE_ENABLED=true`. Until then, pushes produce review
artifacts only. This checkout alone does not create GitHub secrets or enable
publication. The connected GitHub tools do not provide Actions-secret or
variable configuration, and GitHub CLI is unavailable in this environment.

Once the workflow is committed/pushed and those settings exist, a push to
`main` publishes an update automatically after all gates pass. Users then
receive the install dialog on their next background check. A merge to a
feature branch does not publish.

Future Windows publisher signing is optional for this approved beta. To
connect SSL.com eSigner, set all four additional secrets:
`SNIPWISE_ESIGNER_USERNAME`, `SNIPWISE_ESIGNER_PASSWORD`,
`SNIPWISE_ESIGNER_CREDENTIAL_ID`, and `SNIPWISE_ESIGNER_TOTP_SECRET`. CI signs
both the app and installer before creating the manifest. Partial signer
configuration fails; no signer secrets means the approved unsigned beta path.

## Key and artifacts

Public update key: `DHB9XOUId9hsmtxpqymdlUO8AWWWkOVcz0OHKA+pSVw=`.
The private key stays outside the checkout at
`C:\Users\akshi\.snipwise-release\update-signing.key`. Back it up offline.
Losing it means installed users need a new manual installer to trust a new key.

The local first-release files are in `dist/installer/0.3.2/`:

- `SnipWise-Setup-0.3.2-x64.exe`
- `SnipWise-Setup-0.3.2-x64.exe.sha256`
- `snipwise-update.json`
- `snipwise-update.json.sig`

Publish these four files together as the `beta-0.3.2` prerelease only after
owner testing. Keep source code and private keys out of the download repo.
No public release is created merely by building or signing these local files.
