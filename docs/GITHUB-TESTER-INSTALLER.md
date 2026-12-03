# Windows tester download with a normal installer

**Tester experience:** open a GitHub Release, download one
`SnipWise-Setup-<version>-x64.exe`, double-click it, follow the setup wizard,
and launch SnipWise. Testers do not run a command, extract a ZIP, provide a
database URL, or use `Start-SnipWise-Test.cmd`.

Use **GitHub Releases** for this download. GitHub Packages serves package
managers and containers, so it is not the Windows installer page. A Release
can hold the `.exe`, checksum, and tester notes together. See
[GitHub Releases](https://docs.github.com/en/repositories/releasing-projects-on-github/managing-releases-in-a-repository)
and [GitHub Packages](https://docs.github.com/en/packages/learn-github-packages/introduction-to-github-packages).

The ZIP currently in `dist/` is an **owner test build**. It includes a local
API and launcher and must not be offered as this direct-install download.
Build a separate hosted-API release with the steps below. Nothing in this
guide publishes a release automatically.

## 1. Prepare the services and audience

Follow [SHIPPING.md](SHIPPING.md) to run the Go account API at a public HTTPS
origin. Keep the production Neon connection string in the API host's secret
store. The installed app connects to the API; it never connects to Neon.

Create a Google **Desktop app** OAuth client and configure its consent
screen. For a small invited beta, keep the audience in Testing and add each
tester's Google account to the test-user list. Google currently limits that
list to 100 users and testing authorizations expire after seven days. For an
open download, switch the audience to In production and complete any branding
or verification requirements shown for the project. Check the requested
scopes before publishing. See
[Google's audience guidance](https://support.google.com/cloud/answer/15549945).

Decide how testers will get the installer:

| Audience | GitHub access | Google consent |
| --- | --- | --- |
| Invited beta | A private repository requires invited GitHub access; a public repository's prerelease asset is visible to everyone. | Add each tester while OAuth is in Testing. |
| Open beta | Public release or prerelease asset. | Production audience and any required Google review. |

## 2. Build the production app and installer (maintainer only)

These commands are for the person making the release. Testers never use them.
Use a fresh version number for each build and keep real credentials out of
shell history, screenshots, release notes, and Git. A Google Desktop OAuth
client secret is a public-client value embedded in the app; the **Neon URL is
never embedded**.

1. Install Go, Bun, Inno Setup, and the Windows SDK signing tool on your build
   machine. Download the **Evergreen WebView2 Runtime Bootstrapper** directly
   from [Microsoft](https://developer.microsoft.com/microsoft-edge/webview2/).
   The current installer includes that bootstrapper and installs WebView2 only
   when missing. It needs internet in that case; an offline installer would
   need the full standalone runtime instead. See
   [Microsoft's distribution guidance](https://learn.microsoft.com/en-us/microsoft-edge/webview2/concepts/distribution).
2. Run `task test` and `task lint`. Configure the hosted API and Desktop OAuth
   values, then build the public app:

   ```bash
   SNIPWISE_RELEASE_API_URL=https://YOUR-HOSTED-API \
   SNIPWISE_RELEASE_GOOGLE_CLIENT_ID=YOUR-DESKTOP-CLIENT-ID.apps.googleusercontent.com \
   SNIPWISE_RELEASE_GOOGLE_CLIENT_SECRET=YOUR-DESKTOP-CLIENT-SECRET \
   SNIPWISE_UPDATE_PUBLIC_KEY=DHB9XOUId9hsmtxpqymdlUO8AWWWkOVcz0OHKA+pSVw= \
   SNIPWISE_UPDATE_REPOSITORY=AkshitBhandariCodes/DownloadSnipWise \
   SNIPWISE_RELEASE_VERSION=0.3.0 \
   bash scripts/package-windows-release.sh
   ```

   This creates `dist/SnipWise-0.3.0/SnipWise.exe` and `www/`. It must contain
   no `SnipWise-API.exe`, test launcher, `.env`, database URL, local SQLite
   database, recovery words, or Google tokens. The build script checks its
   output for database URL markers. Review the files yourself as well.
3. For a signed beta, sign **that `SnipWise.exe` before it goes into the
   installer** using your code-signing certificate and an RFC 3161 timestamp.
   Verify its signature. Keep the signing key outside this repository. The
   exact certificate-selection options depend on your provider; Microsoft's
   [SignTool guidance](https://learn.microsoft.com/en-us/windows/win32/seccrypto/signtool)
   documents signing and verification.
4. Build the installer from the signed app and Microsoft's bootstrapper:

   ```bash
   SNIPWISE_RELEASE_VERSION=0.3.0 \
   SNIPWISE_WEBVIEW2_BOOTSTRAPPER=/mnt/c/path/to/MicrosoftEdgeWebView2Setup.exe \
   SNIPWISE_ISCC='/mnt/c/Program Files (x86)/Inno Setup 6/ISCC.exe' \
   bash scripts/build-windows-installer.sh
   ```

   It creates `dist/installer/0.3.0/SnipWise-Setup-0.3.0-x64.exe` and a `.sha256`
   file. The Inno Setup build script does **not** sign the installer. Sign the
   installer afterward, verify its signature, then regenerate and verify the
   checksum for the final signed file:

   ```bash
   cd dist/installer/0.3.0
   sha256sum SnipWise-Setup-0.3.0-x64.exe > SnipWise-Setup-0.3.0-x64.exe.sha256
   sha256sum -c SnipWise-Setup-0.3.0-x64.exe.sha256
   ```

   The checksum file contains only the installer filename, not your local
   build path. [Microsoft recommends SHA-256 signatures with a timestamp](https://learn.microsoft.com/en-us/windows/win32/seccrypto/time-stamping-authenticode-signatures).
   The Inno uninstaller signature is a separate signing configuration that
   has not been wired into this repo; validate the uninstall experience on a
   clean Windows profile before making a public release.
   Return to the repo root and sign and verify the final installer manifest as
   described in [Windows beta updates](AUTO-UPDATE.md) before uploading it.

## 3. Setup screens testers will see

The installer definition is [`installer/SnipWise.iss`](../installer/SnipWise.iss).
It explicitly enables the standard wizard pages and includes
[`installer/tester-setup.txt`](../installer/tester-setup.txt):

1. **Welcome** — confirms they are installing SnipWise.
2. **Before installation** — explains local capture, optional Google Drive
   sync, and why recovery words matter. It asks for no credentials.
3. **Destination** — defaults to the current user's local programs folder;
   installation does not request administrator privileges.
4. **Additional tasks** — optional desktop shortcut. A Start-menu shortcut is
   included.
5. **Ready / Installing** — copies `SnipWise.exe` and `www/`; runs the
   bundled WebView2 bootstrapper only if WebView2 is missing.
6. **Finish** — offers to launch SnipWise. Windows also gets a normal
   uninstall entry.

These are **installer** screens. There is no separate in-app onboarding wizard
yet. After launch, the tester can use local clips without an account. In the
Dashboard, **Settings → Account → Continue with Google** starts optional sync;
the existing app then shows the 24-word recovery step on a new account or asks
for those words on a new device. **Settings → Background** controls start at
login. The installer never asks for Neon credentials, OAuth secrets, or the
recovery phrase.

## 4. Test the exact installer before sharing

Use a clean Windows profile or VM that has never run the owner test launcher.
Test both a machine with WebView2 and one without it. Check the displayed
publisher and signature, each wizard page, optional desktop shortcut,
Start-menu launch, ordinary uninstall, and a second install of the same
version. Then test local copying while offline. With the hosted API and Google
test audience ready, test account creation, Drive sync, image and folder sync,
and 24-word recovery on a second clean profile. Test shortcuts in native
desktop apps separately; compatibility remains a beta test item.

If installation asks for a Neon URL or tells testers to run a `.cmd` file,
the owner test bundle was packaged by mistake. Stop and rebuild from step 2.

## 5. Attach the installer to a GitHub prerelease

The legacy [release workflow](../.github/workflows/release.yml) no longer
runs on tag pushes or publishes artifacts; it only builds snapshots when
manually invoked. Use a **non-`v` tag** such as `beta-0.2.1` for the installer.
The updater requires a published beta prerelease with the installer and its
signed manifest; see [Windows beta updates](AUTO-UPDATE.md).

In the public `AkshitBhandariCodes/DownloadSnipWise` repo, open
**Releases → Draft a new release**. Choose or
create `beta-0.3.0` at the tested commit, title it `SnipWise 0.3.0 beta`, mark
it as a **pre-release**, and upload only the signed
`SnipWise-Setup-0.3.0-x64.exe`, its matching `.sha256`, and the signed manifest
files. Save it as a draft
while you verify the files. Publish the prerelease only after the clean-PC
test and signing checks pass. Do not upload the owner test ZIP or a bare
`SnipWise.exe`. GitHub's [release guide](https://docs.github.com/en/repositories/releasing-projects-on-github/managing-releases-in-a-repository)
shows the website steps.

Suggested release notes for testers:

> Download **SnipWise-Setup-0.3.0-x64.exe**, open it, follow the setup screens,
> and choose **Launch SnipWise** on the final page. No terminal or ZIP extraction
> is needed. Local clipboard capture works without sign-in. For Google Drive
> sync, open Dashboard → Settings → Account and save the recovery words shown.
> Please report the Windows version, app version, and steps to reproduce a
> problem; never include recovery words or private clip content.

For a website button, use the version-specific release asset URL, for example
`https://github.com/AkshitBhandariCodes/DownloadSnipWise/releases/download/beta-0.3.0/SnipWise-Setup-0.3.0-x64.exe`.
Replace the tag and filename for each release. GitHub documents
[direct asset links](https://docs.github.com/en/repositories/releasing-projects-on-github/linking-to-releases).
If the repository is private, only people with repository access can open
that URL. The button should go live only after the prerelease is published.

**Release status today:** an unsigned 0.2.1 local-only installer is built under
`dist/installer/0.2.1/` with a signed update manifest and a public
`DownloadSnipWise` feed. It needs a clean Windows install and upgrade test. The
account-enabled build described in this guide has no production API URL,
Google production configuration, or signing certificate yet. The existing
`beta-0.2.0` release predates this updater; the 0.2.1 updater-enabled installer
has not been published.
