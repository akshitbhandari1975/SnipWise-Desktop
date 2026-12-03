# Inline clip shortcuts — approved Windows test design

Status: owner-approved on 2026-10-26; off by default in the local Windows test
build. The owner's video shows a saved clip assigned a
`;name` shortcut and expanded at the caret in another app. This document is the
design gate required by `PROJECT.md` §14 row 20 and
`docs/SUPASTE-PARITY-PLAN.md` §6. Approval is recorded in `PROJECT.md` §14
row 32 and the product-plan avoid-list.

## Behavior and scope

- Any clip may own one unique shortcut name (ASCII letters,
  numbers, `_` and `-`, 1–32 characters). The UI shows the fixed `;` prefix and
  checks collisions case-insensitively. A shortcut contains one to five saved
  clips, including its owner, in the order selected in Settings. Renaming and
  moving a clip leave the shortcut intact. Deleting any member removes the
  group rather than expanding only part of it.
- Typing `;name` followed by Space in an eligible editable field replaces the
  trigger with text/code content, a link URL, a color value, or an image.
  Images use the existing guarded clipboard restore path followed by paste;
  the target must accept image paste and the image becomes the current clipboard
  item. Tab and Enter remain disabled until
  focus-safe handling is proven. An unknown trigger is left
  untouched. No network request is made; only local SQLite is read.
- For a group, text/code/link/color content is inserted in order with spaces
  between items. Each image is pasted separately through the guarded clipboard
  restore path. Mixed groups depend on the receiving editor accepting both
  text and image paste. A group can contain at most 4,000 text characters.
- The feature is off by default. Settings has an immediate master switch,
  plus a per-app exclusion list. Disabling it, signing out, quitting the agent,
  or a failure to install the hook removes the hook and clears its volatile
  match buffer. A tray action can turn it off even when both windows are closed.
- Shortcut definitions are device-local in this test build. The clips may sync,
  but names and ordered references do not. Sync needs a versioned extension to
  the signed canonical op and cross-device merge tests (see `PROJECT.md` row 34).

## Windows boundary

The platform interface in `agent/internal/platform/` owns the entire Windows
implementation. A dedicated message-loop thread installs `WH_KEYBOARD_LL`.
The callback does bounded, allocation-light matching and returns immediately;
UI Automation, SQLite, and injection never run inside it. Injected events are
ignored so SnipWise cannot recursively expand itself. Hook installation and
removal are explicit and observable in Settings.

Eligibility is checked off the hook thread after a possible match. The foreground
window, process, focused control, and input desktop must still match when a
replacement begins. `UIA_IsPasswordPropertyId`, native `ES_PASSWORD`, known
password-manager processes, and secure/elevated desktop uncertainty all veto
expansion. If UI Automation is unavailable, slow, or reports an unknown control,
the answer is **no expansion**. Excluded apps, remote sessions whose focused
control cannot be verified, SnipWise's own windows, and apps at a higher
integrity level are also excluded. These rules do not alter the capture
`Sensitive` guard.
Some rich browser editors report a focused ARIA `textbox` or `searchbox` on a
generic UI Automation pane. Those roles are eligible only after the same
enabled, focusable and non-password checks. Unknown roles abstain.
A focused UI Automation Document by itself can describe a read-only page, so
it needs an independently verified editable role or writable Text+Value
pattern before expansion.
When a rich editor focuses a generic child node, the worker may inspect at most
six UI Automation ancestors for a known Edit or textbox/searchbox role. The
focused child and intermediate ancestors must be Text, Custom, Group or Pane
controls; button-like and unknown kinds stop the walk. Every inspected ancestor
must be enabled and non-password. The matching editor must be keyboard-
focusable, or its actual `GetFocusedElement` child must explicitly report both
keyboard focus and focusability. This path remains off the hook callback and needs
physical-key and secure-field tests before claiming app support.
Desktop composers may place their editor on a different input thread from the
top-level window. Use the foreground input thread for the focus snapshot. A
generic focused child may also inherit a verified UIA Edit ancestor
under the same six-level, enabled, focusable, non-password rules. On providers
with limited UIA roles, a LegacyIAccessible text role may qualify only when it
reports focused, focusable, non-read-only, non-protected, visible and available
states. On Windows amd64 the exact focused HWND's MSAA client object may also
provide the focused text child. This independent role check runs only after UIA
confirms enabled and non-password; UIA focusability and control type are not
required for this path. The foreground app window is also checked when it is a
different HWND from the focused child. A focused, focusable UIA element or
verified ancestor may qualify if it exposes both TextPattern and a writable
ValuePattern. The same MSAA role and state requirements apply. Other roles or
missing flags abstain. During local compatibility tests, Settings may show
reason codes, aggregate attempt/sent counts, and bounded non-content
accessibility role/state and focus-capability flags. It never shows or stores
typed text, clip content, window titles, app names, or accessibility Name/Value.
On a provider that returns a focusable UIA Pane without its keyboard-focus flag,
the exact focused HWND's MSAA client focus may permit the bounded ancestor walk.
Expansion still requires an explicitly focusable UIA Edit, ARIA textbox/searchbox,
or writable Text+Value ancestor, plus a focusable Pane; generic MSAA client focus
cannot by itself authorize insertion. Protected, read-only, hidden, unavailable,
disabled, or password evidence vetoes this route. A failed local check may show
up to seven numeric UIA control types from the ancestry path.
If a focused Pane has no editor ancestor but the focused HWND supplies safe MSAA
client focus, the worker may inspect a bounded raw UIA subtree under that Pane.
Only one explicitly focused, focusable, enabled, non-password Edit, ARIA
textbox/searchbox, or writable Text+Value descendant can qualify, and every
intermediate node must be enabled and non-password. A partial scan, two focus
claims, or no verified editor abstains. The scan never reads accessibility
Name, Value, or text; local diagnostics contain only node and focus counts.
"Sent" means Windows
accepted the injected input, not that the target editor changed.

The matcher retains at most the current `;` plus 32 allowed characters in
memory. Focus/window changes, Escape, editing/navigation keys, mouse focus
changes, or modifier chords clear it. There is no general typing buffer, file,
telemetry field, or keystroke log. Diagnostics may report only hook state,
eligibility reason codes, and expansion success/failure counts; never the
typed trigger or expanded clip content.

On a possible Space match, the hook lets the key through and queues the alias
when Space is released, so the target has received the delimiter first.
The worker verifies focus and field safety, then sends Backspace events for
`;alias ` and inserts the saved text plus Space with `SendInput`. If focus or
another key changes before replacement, it leaves the typed shortcut intact.
The worker must not try to elevate privileges. Text, code, link, and color
expansion do not change the clipboard. Image expansion intentionally replaces
it, like the existing Copy/Paste action.
The expansion length is bounded (proposed 4,000 Unicode code points); larger
clips continue to use the dock's paste action.

One-step Undo is a shipping criterion, not an assumption: test the replacement
in Notepad, Edge/Chrome text inputs and contenteditable, VS Code, and common
chat editors. If `SendInput` makes multiple undo units in an app, exclude that
app until an atomic edit method is available. Never claim universal support.

## Verification before enabling

1. Unit test alias validation, duplicate detection, boundary matching, focus
   resets, injected-event rejection, and the no-content logging invariant.
2. Integration test native and browser password fields, password managers,
   UAC secure desktop, unknown UIA providers, elevated apps, excluded apps,
   focus switching mid-trigger, and install/uninstall failure. No keystrokes
   should be swallowed outside a confirmed expansion.
3. Test English and non-English layouts, IME composition, dead keys, rapid
   typing, and accessibility tools. Disable expansion during composition or
   uncertain translation. Measure false expansions over real editing sessions
   and require zero in the test matrix before release.
4. Verify a single Undo restores the typed shortcut in each supported app;
   recheck that clipboard data and capture guards remain unchanged.
5. macOS requires a separate opt-in Accessibility permission and equivalent
   secure-input abstention design. This Windows implementation does not imply
   macOS support.

Microsoft documents that the low-level hook runs on the installer thread and
can be silently removed after a slow callback, that UI Automation marks
password edit controls, and that `SendInput` is limited by integrity level:
[LowLevelKeyboardProc](https://learn.microsoft.com/en-us/windows/win32/winmsg/lowlevelkeyboardproc),
[UI Automation Edit control](https://learn.microsoft.com/en-us/windows/win32/winauto/uiauto-supporteditcontroltype),
[SendInput](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-sendinput).
