# SnipWise Windows account, sync, and pixel pal test build

This owner test ZIP uses a local API and launcher. Repository maintainers can
follow `docs/GITHUB-TESTER-INSTALLER.md` to make a normal Windows installer for
testers without command-line steps.

This is a portable, unsigned test build. Extract the ZIP, keep both executables
beside `www/`, and double-click **Start-SnipWise-Test.cmd** in your normal
Windows login session. It starts the local account API and then the desktop app.
The API uses the owner's Neon `development` database; it listens only on
`127.0.0.1:8080`. The launcher asks once for the pooled Neon connection string
and saves it encrypted for the current Windows user under
`%APPDATA%\SnipWise-Test\launcher-config.json`. It does not put the database
password in the ZIP. The beta account limit is two devices.
In Neon Connect, explicitly select the `development` branch; the default
branch does not have the test account tables. If you saved the default-branch
connection and see **account unavailable**, double-click
**Reset-SnipWise-Test.cmd**. It closes only processes from this test folder,
clears that folder's saved Neon connection, and asks for the development
branch's pooled connection string. Local clips remain in SQLite.

The launcher defaults to the owner's Google OAuth **Desktop app** client ID.
On a fresh setup, enter the Desktop client secret from Google Cloud once; the
launcher saves it protected for the current Windows user. The Google
Drive API must be enabled, the app's testing
audience must include your Google account, and consent must permit the
`drive.appdata` scope. These Google Cloud settings and live consent remain to
be checked on the owner's machine. Run `Start-SnipWise-Test.ps1 -ResetConfig`
in PowerShell to change the saved setup later.
Google's External **Testing** status makes refresh tokens expire after seven
days, so expect to reconnect Drive during a longer test. Production use
requires changing the OAuth publishing status and validating consent again.

Before testing, use the older SnipWise tray icon's **Quit SnipWise** command.
Older portable copies can remain running and keep owning the dock shortcut;
launch the `SnipWise.exe` inside this newly extracted folder after they quit.
WebView2 must be installed (it is included on most current Windows systems).
Keep the extracted folder in a stable location: start-at-login points to this
exact `SnipWise.exe` path. If you move it, launch the new copy once to refresh
the entry.

## Try it

1. Launch with `Start-SnipWise-Test.cmd`. The borderless dock opens at the top of the screen;
   the tray icon keeps SnipWise available while the dock is hidden.
2. Open **Dashboard → Settings → SnipWise account**. For a new account,
   choose **Create account**, generate and write down the 24 recovery words,
   then click **Continue with Google**. The system browser opens Google's
   sign-in and Drive consent screen once. After consent, SnipWise registers
   this device and connects Drive. An existing account on a fresh device
   must enter the same recovery words before clicking Google; Google sign-in
   alone cannot decrypt end-to-end encrypted clips. Existing email/password
   accounts can click **Connect Google Drive** while signed in; SnipWise uses
   the recovery key saved on this registered device to link the same Google
   email to their vault. If the app says **account unavailable**, reset the test
   bundle's saved Neon connection to the `development` branch as above.
3. In **Google Drive sync**, confirm **Google Drive connected**. Choose **On click**
   or **Automatic**. Click **Sync all clips now** to upload the existing library,
   or select a folder and click **Sync whole folder**. Automatic mode checks in
   the background about every 90 seconds. Sign in on device two, connect the
   same Drive account, and click Sync to restore the library. This flow has
   passed a local two-device encrypted-storage test; live Google OAuth and
   Drive still require hands-on Windows validation.
4. The **pixel pal** appears at a screen corner and hops when a guarded copy is
   captured. Drag it to any of the four corners. It hangs upside down at the
   top and sits at the bottom. Double-click it to open the dock. Use the
   pal's right-click menu for **Settings** or **Hide Pal**. Use the Dashboard
   smile button or the tray's **Show / hide pixel pal** item to restore it.
   The choice survives a restart. The native toast contains no
   clipboard text.
5. Copy plain text, code, a URL, a hex color, or an image/screenshot in another app. The clip should
   appear in the dock within about two seconds, and survive a restart.
6. Use the global shortcut to show or hide the dock. SnipWise tries `Win+V`
   first, then `Ctrl+Shift+V` if Windows reserves `Win+V`. The tray icon can
   always reopen the dock or Dashboard.
7. Drag the dock by its brand bar, or use the top/bottom controls to snap it to the
   screen edge. Use the dock filter to show all, pinned, or favorite clips; pinned
   clips appear first in the dock and Dashboard, while favorites stay in ordinary
   order and appear in the Favorites filter. Pin and Favorite are visible on each card;
   the three-dot menu holds Copy, Add label, Move, New folder, and Delete. Drag text,
   links, code, or colors into accepting inputs. Image drag offers the saved
   PNG file and an HTML image. Drop it on an image upload target or an editor
   that accepts image drops; the receiving app chooses its supported format.
8. Create a parent folder such as **Snipwise** in the Dashboard. Use the small
   **+** beside it, or choose **Inside → Snipwise** in the New folder dialog, to
   create **Design** and **Media and Socials**. The sidebar and Move to folder
   menus indent children. Opening or syncing Snipwise includes its children.
   Use the pencil beside a folder or **Rename folder** on its page to edit its
   name; the nested clips stay in the same folder. Type filter counts update
   for the current folder and search within the newest 200 loaded clips.
   In the Dashboard, click **Select clips**, choose cards, then use **Move to
   folder** or **Actions** to add a label, create one ordered inline shortcut
   from up to five clips, add/remove favorites, pin/unpin, or delete with
   confirmation. The shortcut dialog lets you reorder those clips before
   saving. Shift-click extends the selection through the visible list. Card
   drag is disabled while selecting. The dock has no multi-select mode.
9. On any clip, open **More → Inline shortcut** and save a short
   name such as `intro`. In **Settings → Inline shortcuts**, turn on **Use inline
   shortcuts**. That tab lists every saved shortcut and lets you edit its name,
   add up to five clips, change their order, or remove it. Physically type
   `;intro` followed by Space in a normal Notepad text field; the saved clip
   should replace it. Then try a LinkedIn post, WhatsApp Desktop message,
   Discord Desktop message, Obsidian note, and Antigravity IDE editor. Keep
   **Settings → Inline shortcuts** open to read
   the latest shortcut check reason and aggregate match/sent counts after each
   attempt. A "sent" result means Windows accepted the input, so also verify
   that the target field actually changed and one Undo works. If there is no
   new match, check that the alias and Space were typed with physical keys.
   Rich editors vary, and this build does not claim universal compatibility.
   This opt-in Windows test feature is device-local. It skips
   password and unverifiable fields, and **Pause inline shortcuts** in the tray
   turns the hook off immediately. Text, code, link and color clips insert
   their text with spaces between group members; images use the clipboard and
   paste one at a time where the target accepts them. Clip content may sync,
   but shortcut names and groups do not yet sync. Tab/Enter expansion and
   one-step Undo in every app are still being checked.
10. **Drag a clip OUT by dragging the card body.** This restores the browser drag
   behavior from the earlier working test build in both dock and dashboard.
   Text/code/colors offer text; links offer text and URL; images offer a PNG
   file and HTML image. Some targets show the PNG filename instead of placing
   pixels inline. Use **Copy clip** and paste if that target does not accept
   an image drop. Dropping does not remove the saved clip.
11. Click **Dashboard** to open its own large window with a themed titlebar. The Windows
   taskbar remains visible.
   The dock stays open independently. Search, pin, favorite, label, create folders, move clips
   to folders through the card menu, or delete a clip with confirmation. Click **Copy** to restore text or an image.
   Closing the Dashboard window leaves the dock and tray running.
12. Open **Convert** on text, code, links, colors, and images. The dock expands
   in place for conversion, then returns to its exact prior size and position
   when the converter closes; the Dashboard does not open or move. The Dashboard
   cards have a visible Convert button. Image clips
   can export PNG, JPG, and WebP; link clips can generate a QR image and copy it to
   the Windows clipboard. Test **Copy image** on both a QR result and a saved
   screenshot, then paste each into an app that accepts images. Filter either
   the dock or Dashboard by a label.
13. Close both windows, then copy something in another app. A bottom-center native
   **Pixel pal saved your clip** toast and short, soft bundled click should appear without stealing focus. Close the
   dock from its in-app button to leave SnipWise running in the tray.
   Use the tray menu's **Quit SnipWise** to end capture.
   Re-copy the newest item to check that a deduplicated copy still gives feedback.
14. Open **Settings** from the Dashboard. Choose light, dark, or system mode and
   relaunch to check persistence. Record or select a dock shortcut; a conflicting
   chord is rejected without dropping the current one. Start-at-login defaults on:
   the app starts hidden in the tray in your Windows login session. History cleanup
   defaults to **Never**. If you choose 1 month, 6 months, or 1 year, ordinary older
   clips are removed immediately and then daily; pinned and favorite clips stay.

The local SQLite database stays under your Windows user profile's
`AppData/Roaming/SnipWise-Test` directory, separate from installed SnipWise
builds. For a recovery test, use another Windows profile or VM, and keep a
backup of the first profile's local app data. A private
loopback API serves the bundled UI; it accepts only requests carrying its
per-launch token and same-origin browser context.

## Current limits

- Screenshots are bounded to 1568 pixels on the long edge and saved as PNG in
  this test build. WebP compression and OCR are still pending.
- Capture currently supports UTF-8 text and PNG image data from the native adapter. Source app
  attribution is not available, so captured clips show **Clipboard**.
- The library loads the newest 200 clips. Search currently filters those loaded
  clips; server-side pagination and full-history search are next.
- Google OAuth and live Drive upload have not yet been exercised with the
  owner-created Desktop OAuth client. A real Drive connection is opt-in.
- The API is local for this test build. A public HTTPS API, mobile viewer,
  billing, and team spaces are not bundled.
- Automatic sync checks about every 90 seconds; it is not instant push.
- The API lacks public-release controls such as sign-up abuse limits, email
  verification, and production hosting. Invite a small test group first.
- This is an unsigned portable build for testing, not a signed installer.
- macOS parity and measured hotkey latency remain release gates.

If the shortcut is unavailable, use the tray icon. If the app opens with an
empty dock, copy a small text sample and reopen it; sample clips are no longer
shown in the packaged app.

If the button shows **Tray only**, another process owns both shortcuts. Quit
older Snipwise or clipboard-manager instances before retesting the chord; the
test app does not change Windows keyboard settings.
