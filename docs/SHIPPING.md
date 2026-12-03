# Shipping SnipWise to other people

For a direct-download Windows beta with installer screens and no commands for
testers, follow [the GitHub tester installer guide](GITHUB-TESTER-INSTALLER.md).

The Windows test bundle (`Start-SnipWise-Test.cmd`) runs a private copy of the
account API on your PC and connects it straight to your Neon database. That is
fine for you and impossible to ship: everyone would need your database
password. A shippable build has three parts:

1. **One hosted API** that holds the database credential as a server secret.
2. **A Google OAuth consent screen in production**, so anyone can sign in.
3. **A release `SnipWise.exe`** with the API address and Google client baked
   in, so people just double-click it.

Clipboard content never touches the API in any of this. It only handles
accounts, devices and entitlements. Encrypted clips go straight from each PC to
the user's own Google Drive.

## Why you see "Access blocked: Snipwise-Desktop has not completed the Google verification process"

Your OAuth consent screen is in **Testing** mode. In Testing, only Google
accounts on the test-user list can sign in, and everyone else gets
`Error 403: access_denied`.

**To test sync today (2 minutes):**

1. Open [Google Cloud Console → Google Auth Platform → Audience](https://console.cloud.google.com/auth/audience)
   for the project that owns the Desktop OAuth client.
2. Under **Test users**, click **Add users** and add every Google account you
   will test with (for example `akshitbhandaricodes@gmail.com` and your second
   account). Up to 100 are allowed.
3. Try **Continue with Google** again. You will see an "unverified app" warning
   screen; choose **Continue**. That warning is expected in Testing.

**To let anyone sign in (before launch):**

1. In **Branding**, set the app name, support email, logo, a homepage, a privacy
   policy URL and a terms URL on a domain you own. Verify that domain in Google
   Search Console.
2. In **Audience**, click **Publish app** (Testing → In production).
3. Keep the requested scopes to `openid`, `email`, and `drive.appdata`.
   `drive.appdata` is a **non-sensitive** Drive scope. Google says apps using
   only non-sensitive scopes do not require sensitive-scope verification, though
   production branding may need verification before the app name and logo show.
   Check the Google Auth Platform Verification Center for this project's exact
   status. Do not add broader Drive scopes without reviewing their requirements.

## You only run the launcher once

`Start-SnipWise-Test.cmd` is needed only the first time (to save the Neon
connection string and Google client details in your Windows profile). After
that, double-click `SnipWise.exe`, or let it start with Windows: it starts the
local account API itself, restarts it if it stops, and the API creates or
updates its database tables on startup.

## If sign-in says "account service is not ready" or "account unavailable"

The API is running but its database has no SnipWise tables. This happens when
the launcher was given the connection string of a different Neon branch (for
example `main` instead of `development`). Either:

- run `Reset-SnipWise-Test.cmd`, then `Start-SnipWise-Test.cmd`, and paste the
  **development** branch connection string (Neon → Connect → branch
  `development`, database `snipwise`, pooled); or
- restart SnipWise: the API now applies any missing tables itself on startup.

The launcher now stops with the exact reason, and the app shows it too.

## Testing sync end to end

Do this on two Windows profiles or two PCs, after adding both Google accounts
(or one account on both machines) as test users.

1. **PC A:** Settings → **Continue with Google** → consent in the browser →
   SnipWise shows 24 recovery words. Write them down, tick the box, **Finish
   sign-in**. The title-bar pill changes from *Sync off* to a sync status.
2. If the pill says **Connect Drive**, click it and approve the Drive
   permission.
3. Copy a few clips (text and an image), put one in a folder, and press the pill
   (*Sync now*). It should say how many changes went up. You can also sync one
   folder (cloud icon on the folder in the sidebar) or one clip (card menu → *Sync
   this clip*).
4. **PC B:** install the same build, **Continue with Google** with the same
   account. SnipWise asks for your recovery words (the vault already exists);
   enter them and **Unlock**. Press *Sync now*: the clips and folder from PC A
   appear, including the image.
5. Edit or pin a clip on B, sync, then sync A. The change appears on A.
6. Failure checks: turn Wi-Fi off and copy (capture still works, the pill shows
   *Sync failed · Retry* only if you press it), turn Wi-Fi back on and retry.

While testing with the local API, both PCs must reach the same API. A second PC
cannot reach `127.0.0.1` on your machine, so real two-PC testing needs the
hosted API below. A second Windows user profile on the same PC can use the
local test bundle.

## 1. Host the API (Fly.io example)

```bash
fly auth login
fly launch --no-deploy --copy-config --config infra/fly/api.fly.toml
fly secrets set --config infra/fly/api.fly.toml SNIPWISE_DATABASE_URL="postgresql://…neon…/snipwise?sslmode=require" SNIPWISE_GOOGLE_CLIENT_ID="…apps.googleusercontent.com"
fly deploy --config infra/fly/api.fly.toml
curl https://snipwise-api.fly.dev/readyz
```

Use a Neon **production** branch (not `development`). The API creates and
updates its tables on startup, so no separate migration step is needed. The API listens on `PORT`, forces
HTTPS at Fly's edge, and rate-limits sign-in attempts per client IP using
`Fly-Client-IP`. Railway or Render work the same way: set the same environment
variables and use `infra/dockerfiles/api.Dockerfile`.

## 2. Build the release app

```bash
SNIPWISE_RELEASE_API_URL=https://snipwise-api.fly.dev \
SNIPWISE_RELEASE_GOOGLE_CLIENT_ID=…apps.googleusercontent.com \
SNIPWISE_RELEASE_GOOGLE_CLIENT_SECRET=… \
SNIPWISE_UPDATE_PUBLIC_KEY=DHB9XOUId9hsmtxpqymdlUO8AWWWkOVcz0OHKA+pSVw= \
SNIPWISE_UPDATE_REPOSITORY=AkshitBhandariCodes/DownloadSnipWise \
SNIPWISE_RELEASE_VERSION=0.3.0 \
bash scripts/package-windows-release.sh
```

`dist/SnipWise-0.3.0/` then contains `SnipWise.exe` and `www/`. The script
rejects a local/test API, an invalid client ID, an existing version folder,
or an artifact containing a database URL marker. It never prints the OAuth
client secret. The public build excludes the local test API launcher and uses
only the baked hosted API address, even if a machine has an old test override
in its environment. Double-clicking
`SnipWise.exe` is enough: no launcher, no local API, no database credential.
Google treats a Desktop OAuth client secret as non-confidential (the sign-in
uses PKCE and a loopback redirect), so baking it into the app is the documented
pattern for installed apps.

## 3. Package and publish for the website

The command above creates a portable release folder, **not an installer**.
For a local per-user installer build, install Inno Setup on Windows, download
the **Evergreen WebView2 Runtime Bootstrapper** from
[Microsoft](https://developer.microsoft.com/microsoft-edge/webview2/), then run
from WSL (using your actual bootstrapper and `ISCC.exe` paths):

```bash
SNIPWISE_RELEASE_VERSION=0.3.0 \
SNIPWISE_WEBVIEW2_BOOTSTRAPPER=/mnt/c/path/to/MicrosoftEdgeWebView2Setup.exe \
SNIPWISE_ISCC='/mnt/c/Program Files (x86)/Inno Setup 6/ISCC.exe' \
bash scripts/build-windows-installer.sh
```

This writes `dist/installer/0.3.0/SnipWise-Setup-0.3.0-x64.exe` and its `.sha256`.
It is **unsigned** until you sign the app executable and installer with your
release certificate; the script never reads a signing key. Sign the app before
building the installer, sign the installer afterward, then regenerate its
checksum. The installer adds
Start-menu and optional desktop shortcuts, checks for WebView2 Runtime,
installs Microsoft's bootstrapper if needed, and provides ordinary uninstall.
It does not include the local test API or database credential.

**Do not use a `v*` tag to distribute this installer yet.** The legacy
`.github/workflows/release.yml` no longer runs on tag push or publishes; its
manual path only builds different GoReleaser snapshots. Use
the beta installer path in [AUTO-UPDATE.md](AUTO-UPDATE.md) until a reviewed
release workflow builds and validates these exact signed artifacts.

Before announcing it publicly, finish the gates below and test the signed
installer on a clean Windows profile that has never run the test launcher.

1. Build a versioned installer from `dist/SnipWise-<version>/`, sign the
   executable and installer, and produce a SHA-256 checksum file. The installer
   must install for the logged-in user, arrange WebView2, and offer an ordinary
   uninstall path. Never include `Start-SnipWise-Test.cmd`, a Neon URL, recovery
   words, Google tokens, `.env`, or a user database.
2. Verify the exact installer against the hosted production API and Google
   production OAuth consent on two clean PCs. Exercise offline capture,
   encrypted text/image/folder sync, recovery on PC B, sign-out, update and
   uninstall. Inline shortcuts need the physical-key and secure-field matrix
   in `docs/INLINE-SHORTCUTS-DESIGN.md`; they are still a test feature.
3. When the owner is ready to publish, attach the installer, checksum, and
   release notes to a versioned **GitHub Release**. GitHub Packages is a
   package registry, not the normal end-user download page for this app. Put a
   Download for Windows button on the website pointing to that release asset
   and keep older versions and change notes accessible. Publishing any release
   requires a separate owner action; this local work does not commit or push.
4. Review the repository and generated artifacts for credentials before any
   public repository or release. Keep the Neon connection string in the hosted
   API's secret store, and the Google Desktop OAuth client in the installed
   app only as a public-client credential. PKCE protects that authorization
   flow; a desktop client secret is not a reliable secret. Document the Drive
   data scope and recovery behavior in the public privacy policy.

GitHub describes binary assets under
[Releases](https://docs.github.com/en/repositories/releasing-projects-on-github/about-releases)
and provides [stable release links](https://docs.github.com/en/repositories/releasing-projects-on-github/linking-to-releases).

## 4. Why the 24 words and Neon exist

The **24 words recover the encryption key** for a new device. Google login
confirms identity and grants the app access to private Drive storage; it does
not know the vault key. If the words were removed without a replacement key
transfer or recovery method, a new PC could sign in yet be unable to decrypt
old clips. Existing-device pairing or a separately designed recovery passphrase
could improve this flow while preserving end-to-end encryption. Google-only
recovery would require entrusting Google or the SnipWise server with the key,
changing the privacy model in `PROJECT.md` §4 and §14.

Neon Postgres stores the control plane's account, session, device public-key,
enrollment and entitlement records. It does **not** store clipboard plaintext
or image blobs: devices encrypt those and transfer them through the user's own
Drive. SnipWise can work entirely locally when sync and account features are
off. Replacing the control plane with direct Google-only sync is a possible
different product design, but it must replace device authorization, recovery,
and any subscription checks and update the security protocol before release.
The current release path hosts the existing Go API with a production Neon
branch; the desktop app never connects directly to that database.

## 5. Still required before a public launch

- **Code signing.** Unsigned `.exe` files trigger SmartScreen warnings. Use a
  CA-issued OV certificate where Microsoft Artifact Signing is unavailable,
  and sign `SnipWise.exe` in the release process. EV no longer grants instant
  SmartScreen trust. A Microsoft Store MSIX route can provide Store signing.
- **Installer and updates.** Wrap the bundle in an installer (Inno Setup or
  WiX/MSIX) that installs per-user, adds a Start-menu entry, bundles the
  WebView2 bootstrapper, and offers start-with-Windows. Add an update check.
- **macOS** is a separate milestone (`PROJECT.md` §12 phase 2).
- **Privacy policy and terms** on your domain (also needed for Google).
- **Run the private beta** in `docs/PRODUCT-ENGINEERING-PLAN.md` before charging.
