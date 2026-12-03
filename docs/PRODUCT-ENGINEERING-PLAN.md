# Snipwise product and engineering plan

**Status:** Approved by the owner on 2026-10-16. The sequence and privacy
rules are recorded in `PROJECT.md` §14; implementation is underway. Prepared 2026-10-16
from the owner's pasted "GitHub for Clipboard" plan, `PROJECT.md`,
`docs/LOCAL-FIRST.md`, and the current repository.

## Recommendation

Build the product in this order: **reliable private desktop clipboard →
reusable personal library → encrypted personal sync → paid convenience →
explicit team sharing**. The first compelling promise is: *copy something,
find it instantly, and use it again without thinking about the app*. Treat
"GitHub for Clipboard" as an internal exploration metaphor, not the launch
positioning. GitHub implies publishing, collaboration, and version control;
clipboard history is private and often sensitive by default.

The initial user to learn from is a developer or designer who moves among
browser, editor, and design tools and reuses links, code, colors, and text.
Validate that audience with interviews and observed workflows rather than
assuming every clipboard user wants all 31 conversions or team vaults.

## What the pasted plan gets right—and what changes

| Proposal | Recommendation | Reason |
|---|---|---|
| Offline capture, guarded restore, fast hotkey dock | Keep as the immediate product | This is the daily habit and the current Phase 1 gate. |
| Go agent and services, React webview, shared domain model | Keep | These are decided in `PROJECT.md` §14. |
| Control-plane-only server and E2EE sync | Keep | Cloud clipboard data must remain encrypted and bypass our server. |
| Drive `appDataFolder` for a user's own sync | Keep as a hypothesis; validate the protocol | It is private per user and app. The proposed head-pointer protocol still needs file-ID discovery and recovery testing. |
| Drive `appDataFolder` for shared team folders | Do not build | [Google forbids sharing files in `appDataFolder`](https://developers.google.com/workspace/drive/api/guides/appdata). A future shared vault needs a separate shared storage design. |
| Teams, RBAC, SSO, audit log, org schema now | Defer | This is a second product with key distribution, revocation, permissions, support, and sales work. Do not put `org_id` or `vault_id` on every local snip during the personal MVP. |
| Automatic clipboard-to-team-folder sharing | Reject as a default | Capture stays private. A user must explicitly publish a selected item to a shared space. |
| `Win+V` replacement via a toggle or keyboard hook | Test before promising | [Microsoft reserves Windows-key shortcuts for the OS](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-registerhotkey). Use a reliable configurable shortcut and test `Win+V` experimentally on supported Windows versions. Do not change system settings or install a low-level hook as a routine path. |
| $4 Pro, $39 lifetime, $8 Teams and >99% gross margin | Treat as unvalidated commercial hypotheses | [R2 bills storage and operations](https://developers.cloudflare.com/r2/pricing/), and support, identity, billing, and payment costs remain. A lifetime plan with managed storage needs a cohort cost model before sale. |
| Team sharing as the differentiator | Reframe | [Raycast](https://www.raycast.com/teams) and [Paste](https://pasteapp.io/teams) already offer shared snippets. Differentiate through a Windows + macOS local-first capture/retrieval experience, conversion where it saves time, and explicit privacy controls. |

**Architecture correction to validate during sync:** Drive `files.get` requires
a file ID, and Google documents `files.list` for discovering IDs. A path such
as `heads/<device_id>.json` is not itself a Drive API address. The localfs
prototype should prove a manifest or cached-ID recovery strategy before the
Drive adapter claims it can avoid listing entirely. See [Drive search and file
ID guidance](https://developers.google.com/workspace/drive/api/guides/search-files).

## Starting point at approval

This repository has guarded UTF-8 text capture, local SQLite/FTS5, folder
operations, and a text restore service. The React dock and dashboard use demo
clips. The running agent has no native tray, registered hotkey, embedded
webview, or authenticated IPC. Native toasts are specified through an
interface and tested at the app layer, but no notification adapter is wired
in `main.go`. Images are intentionally skipped until a real asset transaction
exists. The API currently exposes health, readiness, and version only.

Do not report any of these missing pieces as shipped. `docs/LOCAL-FIRST.md`
contains the more detailed implementation inventory.

**Implementation update (2026-10-16):** A portable Windows local test bundle
now includes the tray, hotkey fallback, embedded WebView2, a generated
protobuf contract, authenticated loopback CRUD for the library, local label
persistence, and real clip restore. A native post-commit event refreshes the UI,
with polling as a recovery fallback; WebSocket streaming remains pending. Image
capture and restore, measured latency, real-app
security testing, macOS parity, signing, and sync remain open gates. See
`docs/WINDOWS-TEST-BUILD.md` for what the owner can test today.

## Delivery sequence and exit gates

### 1. Make the desktop loop real (Phase 1)

1. Verify the existing text capture and self-write guard on real Windows
   applications and password managers. Exercise restarts, rapid bursts,
   duplicate content, and clipboard ownership changes. Capture must remain
   fully offline and never store an item carrying the native Sensitive mark.
2. Build the Windows tray, global hotkey, warm webview host, and focus/close
   behavior behind `agent/internal/platform/`. Register a reliable default
   chord first; run a compatibility spike for `Win+V` without assuming it can
   be claimed. Keep the hotkey path free of DB and network calls.
3. Build the authenticated loopback IPC from `PROJECT.md` §4.5 and generated
   protobuf contract/client. Replace demo clips with SQLite-backed list,
   search, folders, pin/favorite, and restore. Stream committed captures to
   the visible UI. Ensure selecting or restoring a clip never creates an
   unintended new entry.
4. Add image capture as an atomic local asset + metadata transaction, with
   actual image restore and the planned WebP bounds. Persist labels only when
   their domain and sync semantics are specified. Wire content-free native
   notifications after successful commit, with a visible local preference.
5. Repeat the user journey on macOS with the same guard and latency gates,
   then package and sign both desktop builds. Mac parity is a release gate,
   not an optional later polish item.

**Engineering gate:** On specified test hardware, the dock is visible within
100 ms at p95 when warm and offline; copy → saved → search → restore works
across restart; no duplicate from a restore; no Sensitive-marked item reaches
hashing or storage; image failures do not create broken rows. Test with real
apps and password managers on both OSes, not only mocks.

**Product gate:** Recruit 12–15 target users for a two-week private beta.
Measure whether they can find and reuse a clip without explanation, their
repeat use on five of seven days in week two, and the specific moments when
they return to the OS clipboard. These are proposed learning thresholds, not
claims of current demand. Fix trust and retrieval failures before building a
cloud console.

### 2. Prove personal sync (existing Phases 3–4)

Implement and test `localfs` first: append signed ops, encrypt payloads and
blobs, replay idempotently, recover a lost/corrupt head, and converge after a
device is offline for 30 days. Conduct a security review of key storage,
recovery, revocation, and metadata leakage. Then validate Google Drive
`appDataFolder` file-ID discovery, OAuth, quotas, and conflict behavior.
Finally add account/device control-plane endpoints and a minimal console
needed for pairing, recovery, and billing. The server never receives plaintext
or proxies encrypted user bytes.

**Gate:** Two real devices converge across offline periods and restarts;
recovery and revocation drills pass; deleting or stopping the control-plane
server does not break local capture, search, or restore. Do not call sync
production-ready from in-memory or single-process tests.

### 3. Validate revenue before committing to pricing (existing Phase 5)

Offer paid managed-storage convenience only after personal sync works and
there is usage evidence. Price test with actual prospects. Model storage,
R2 operation mix, auth, payment fees, support, and refunds per active user.
Keep the existing `PROJECT.md` §14 price points as current decisions until
the owner explicitly changes them; this proposal recommends reviewing the
lifetime offer before any managed-storage sale. Use short-lived scoped access
for direct device ↔ R2 transfers; [R2 supports direct uploads via presigned
URLs](https://developers.cloudflare.com/r2/objects/upload-objects/).

### 4. Explore teams only with a design partner (existing Phase 7)

Interview at least several teams with a repeated need to share approved
snippets, colors, links, or templates. The team product is **publish to a
shared vault**, never automatically share personal history. Define separate
vault membership, encryption keys, revocation, rotation, audit semantics, and
storage first. Ed25519 signing keys do not by themselves specify the
recipient-encryption scheme; design and review that exchange explicitly.
Prototype one shared vault with a real partner before adding org-wide schema,
SSO, retention policies, or a Teams price. A managed object store can host
ciphertext directly without making the API a data plane.

## Work to deliberately avoid during the desktop beta

- Team tables, vault fields on personal snips, SSO, and an enterprise console.
- A low-level keyboard hook or Windows settings changes just to claim `Win+V`.
  The owner approved a narrow exception for opt-in local `;alias` expansion on
  2026-10-26 after reviewing `docs/INLINE-SHORTCUTS-DESIGN.md`; it stays behind
  `agent/internal/platform/` and is not used to claim the `Win+V` chord.
- AI, semantic search, and conversion breadth work that does not improve
  observed retrieval/reuse tasks. Keep the existing TypeScript converters.
- Promises of guaranteed password exclusion, zero total COGS, instant team
  convergence, or a specific cloud gross margin before platform testing.

## Paid v1 ship gate (updated after Windows Test 8)

The portable Windows ZIP is a test build. The first paid SaaS release needs all
of the following outcomes demonstrated with real applications and devices:

1. **Clipboard reliability:** text, code, links, colors, screenshots, images,
   and any advertised file/rich-text formats capture and restore across a
   published app matrix. QR and image copy, external drag/drop, rapid copying,
   restart recovery, and the global shortcut must pass without silent failure.
   Measure warm hotkey visibility at p95 against the 100 ms target. Keep a
   fallback shortcut when Windows owns `Win+V`.
2. **Trust controls:** preserve the Sensitive guard; add an obvious pause
   control, per-app exclusions, clear/export/backup flows, and separate
   notification/sound preferences. Validate that excluded or sensitive bytes
   never reach storage or diagnostics.
3. **Fast reuse:** full-history local search, keyboard-first selection, pin,
   favorite, folders, labels, and the conversions people actually use must
   work with a large library. Trim unreliable conversion options before sale.
4. **Platform parity:** meet the same capture, restore, guard, and latency
   gates on macOS, then sign/notarize the app. Linux is a separate platform
   project: the current non-Windows desktop host is headless, and X11/Wayland
   clipboard, hotkey, tray, and drag/drop behavior need explicit adapters and
   testing. Do not advertise Linux support from a Go cross-compile alone.
5. **Private personal sync:** two real devices converge after offline periods;
   encrypted blob and op transport, pairing, recovery, revocation, and Drive
   file-ID recovery pass independent security and failure testing. Local use
   remains available without sign-in or service access.
6. **Safe distribution and support:** signed installers, update/rollback,
   migration and data-recovery drills, clear error reporting without clip
   contents, privacy/support docs, and an opt-in diagnostic path are ready.
   Billing and entitlement flows can launch only after the personal sync and
   cost gates pass.
7. **Product proof:** run the approved 12–15-user, two-week private beta and
   resolve the repeated return-to-OS-clipboard moments before paid launch.

Team vaults, AI actions, semantic search, and Linux support remain later
investments unless beta evidence changes the owner's priority.

## Decisions for the owner

1. Approve the **desktop → personal sync → paid → teams** sequence, keeping
   team vaults out of the immediate implementation?
2. Approve **private by default, explicit publish** as the rule for any future
   shared clips?
3. Allow us to test and document a **reliable fallback hotkey** if `Win+V`
   cannot be registered on a supported Windows setup, then discuss any
   change to `PROJECT.md` §1.4/§14 after that evidence?
4. Keep the current price points only as planning hypotheses until customer
   and cost validation, especially for managed-storage lifetime access?

These four decisions were approved by the owner on 2026-10-16. `PROJECT.md`
remains authoritative for architecture and records the approved decisions.
