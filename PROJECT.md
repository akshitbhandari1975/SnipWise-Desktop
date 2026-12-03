# Snipwise — Project Brief & Architecture

> **Purpose of this file:** a single source of truth for humans *and* AI coding agents.
> A new agent with no prior context should read this and know what we are building, what
> we are deliberately not building, and why every load-bearing decision was made.
> If a decision here has a stated rationale, do not "improve" it without reading the rationale.

- **Status:** pre-launch · the public Windows beta channel is live with automatic signed-manifest updates from the separate public download repository. It includes local guarded capture, Dashboard, the full-feature Quick dock inside the animated island, conversion/organization/drag-out, pixel pal, and default-on inline shortcuts for new installations. Account/Drive UI and Nearby sharing remain excluded. The installer is unsigned by owner approval; its Ed25519 update manifest is signed and verified. Every enabled push to `main` runs quality, installer, smoke-install, resumable publication, and post-upload byte-verification gates. Physical Windows drag, inline-editor, and live-upgrade checks remain owner release gates.
- **Last updated:** 2026-11-04 (row 56)
- **Owner:** Snipwise
- **License:** MIT

---

## 1. The Vision

### 1.1 In my own words

> I want to build an application for Windows and Mac users, for laptops, that catches their
> snips and helps them store, categorize, customize, convert, and make folders out of them.
> It should work exactly how the built-in Windows clipboard works — the `Win+V` experience.
> I want the whole backend in Go. The frontend in TypeScript. It has to be a syncable system,
> and I'm planning to store the snips in the user's own Google Drive, but I'm open to other
> clouds, free and paid. And I want to plan the whole thing as a SaaS — something that gives
> me sales, and that is technically so good it can't be ignored.
>
> *First focus: the Go backend. The frontend maps later, once I know exactly what I want.*

### 1.2 What Snipwise is

A **local-first clipboard manager** for Windows and macOS.

It silently watches the clipboard, auto-classifies what you copy, stores it on your machine,
and gives you a `Win+V`-equivalent popup plus a searchable dashboard to organize, search,
and **convert** what you've copied.

- **Catches** everything you copy — text, code, links, colors, images, file lists
- **Categorizes** automatically — 5 snip types, detected from real clipboard MIME types
- **Stores** locally, always, with no account required
- **Organizes** into folders, with pinning, favorites, search, and filters
- **Customizes** — per-type accent colors, themes, global hotkey rebinding
- **Converts** — 31 built-in converters (case, encoding, JSON↔YAML, JSON↔CSV, MD↔HTML,
  QR codes, color space conversion, image export)
- **Syncs** across devices, end-to-end encrypted, into storage *you* own

### 1.3 The problem it solves

People copy things and lose them. The `Win+V` clipboard history is capped at 25 items,
isn't searchable, can't be organized, can't be transformed, and vanishes when you
reboot. Existing clipboard managers either dump everything into one flat list, or upload
your clipboard to a server you don't control.

Clipboard contents are also unusually sensitive: passwords, API keys, internal URLs,
customer data. A clipboard manager has an outsized trust problem. Snipwise's answer is
**radical local-first + provable E2EE** — so trustworthy that it can be the default
rather than a setting.

### 1.4 Non-negotiables

These are decisions, not preferences. Do not revisit without explicit discussion.

| # | Constraint | Why |
|---|---|---|
| 1 | **Backend is Go** | One codebase for the desktop agent and the cloud services. The op format and domain model literally cannot drift. |
| 2 | **Frontend is TypeScript** | React for the agent's embedded UI; Next.js for the cloud console. |
| 3 | **Windows and macOS are both first-class** | Not Windows-first-with-mac-support. `Win+V` / `Cmd+Shift+V` parity on both. |
| 4 | **Must feel as fast as `Win+V`** | Hotkey → visible in <100ms. Test whether `Win+V` can be claimed on supported Windows versions; provide a reliable configurable fallback when the OS reserves it. The habit *is* the product. |
| 5 | **Works fully offline** | Every feature except sync. No network call on the hotkey path, ever. |
| 6 | **E2EE is mandatory for all cloud sync** | Clipboard data contains credentials. Trust is the product. |
| 7 | **The agent has a UI** | An embedded webview hosted by the Go agent — not a separate process, not a browser tab. |
| 8 | **The server never sees clipboard content** | Control plane only. See §4.2. |

### 1.5 Explicit anti-goals

State these clearly so nobody drifts into them.

- ❌ **Not a note-taking app.** Clipboard history, with folders — not documents, notes, or a wiki.
- ❌ **Not an automation tool** (v1). Recipe chains and scripting are phase 6+.
- ❌ **Not a team collaboration suite** until phase 7. Teams are a revenue tier, not the product.
- ❌ **Not a browser extension or web app.** A web page cannot watch a clipboard.
- ❌ **Not multi-user real-time collaborative editing.** Sync is device-to-device convergence.
- ❌ **Never a hosted-auth dependency.** We own auth.
- ❌ **Never a data proxy.** Ops do not flow through our servers.

### 1.6 Success criteria

| Phase | Metric |
|---|---|
| 1 | Registered hotkey → popup visible in <100ms on Windows, fully offline; test `Win+V` compatibility separately |
| 3 | Two devices converge; a device offline 30 days syncs correctly; killing the server breaks nothing |
| 5 | A paying customer completes the full purchase → sync flow unaided |
| 6 | Full-text + semantic search across 50k snips in <100ms, entirely local |
| — | North star: **users who have rebound `Win+V` to Snipwise and never think about it again** |

---

## 2. Product Scope

### 2.1 Feature set

| Area | v1 (phase 1–2) | Later |
|---|---|---|
| Capture | text, code, link, color, image; auto-detect; 600ms→event-driven | file lists, rich text fidelity |
| Popup | `Win+V` / `Cmd+Shift+V`; type-to-filter; `↑↓` + `Enter`; category tabs; quick actions | customizable action rows, preview pane |
| Dashboard | masonry grid, folders, pin, favorite, search, type filters | smart folders, tagging, bulk actions |
| Convert | all 31 converters, grouped by category | user-defined converters |
| Security | `Sensitive` guard (never store passwords from 1Password/Bitwarden) | on-device redaction rules |
| Settings | hotkey rebind, theme, notifications, storage usage, privacy | — |
| Sync | Owner test draft: opt-in personal E2EE Google Drive, manual/background and whole-folder actions | WebDAV/S3, hosted production API, mobile viewer |
| AI | — | summarize, translate, extract structured data, explain-error, snippet→code |

### 2.2 Snip types

`text` · `code` · `link` · `color` · `image`

Each gets a distinct accent color, used on badges, filter chips, and a faint tint inside card previews.
Type color identifies the content category. Source attribution may also display the
source application's authentic mark in its original colors; that color identifies
the application, not the snip type. These marks are bundled for offline use.

---

## 3. Distribution — two different problems

These are frequently conflated. They are not the same problem, and conflating them will
produce a broken plan.

| Thing | How it ships | Containerized? |
|---|---|---|
| **Cloud API, worker, DB** | Docker image → Fly.io / Railway / any VPS / K8s | ✅ Yes — this is what containers are for |
| **Desktop agent** | Signed native installer: `.msi`/NSIS `.exe` + notarized `.dmg` | ❌ **Impossible and unnecessary** |

A container cannot touch the OS clipboard, own a tray icon, or hold a global hotkey.
Containers are for the *services*; GoReleaser produces signed native binaries for the
*agent*.

**Build matrix:** the agent core cross-compiles with `CGO_ENABLED=0` for Windows from any
machine. macOS is built on `macos-latest` (cgo for the webview, plus code signing and
notarization — which we'd need regardless).

---

## 4. Architecture

### 4.1 System shape

```
┌───────────────────────────── USER LAPTOP ─────────────────────────────┐
│  snipwise-agent  (Go)                                               │
│  ├── tray · global hotkey · clipboard watcher                       │
│  ├── MIME classifier · guards (sensitive / self-write / dedupe)     │
│  ├── local SQLite (FTS5 + local vector index)                      │
│  ├── sync engine (op log → CRDT fold → transport)                  │
│  ├── crypto (E2EE, Ed25519, Argon2id)                              │
│  └── webview host ──► apps/agent-ui  (React/TS)                     │
│                                                                     │
│  Works 100% offline. Zero network calls unless sync is enabled.     │
└──────────────────────────────┬──────────────────────────────────────┘
                               │  ops (ciphertext) + blobs
                               │  never proxied through our server
            ┌──────────────────┴──────────────────┐
            ▼                                     ▼
   ┌────────────────────┐              ┌────────────────────┐
   │ FREE TIER          │              │ PAID TIER          │
   │ Google Drive       │              │ Cloudflare R2      │
   │ appDataFolder      │              │ (S3-compatible)    │
   │ user's own 15GB+   │              │ zero egress        │
   │ $0 to us           │              │                    │
   └────────────────────┘              └────────────────────┘
            └──────────────────┬──────────────────┘
                               ▼
            ┌──────────────────────────────────────────┐
            │  snipwise-api  (Go · Docker)             │
            │  control plane only:                     │
            │  identity · entitlements · billing       │
            │  device registry (public keys)           │
            │  storage pointers · push hints           │
            │  CANNOT read clipboard content           │
            └──────────────────┬───────────────────────┘
                               ▼
            ┌──────────────────────────────────────────┐
            │  console  (Next.js)                      │
            │  account · billing · history · teams     │
            └──────────────────────────────────────────┘
```

### 4.2 The decision everything follows from

> **The server is a control plane, not a data plane.**
> Ops and blobs move **device → object store → device**, directly.
> The server is only ever asked *"is this user allowed to do this?"*

Why this matters:

- **Free-tier COGS is structurally $0.** Not cheap — the bytes live in the user's own
  Drive. *Abuse is also free for us*, so there is no fraud vector worth defending.
- **No egress bill.** A competitor paying $0.09/GB to proxy clipboard history cannot
  match a $0 free tier. **This is the moat.**
- **The server is one small Go container.** Identity, billing, entitlements, device keys.
  Not a data-intensive backend.
- **Kill the server and nothing breaks.** Ops are self-verifying and transport-agnostic.
  The "you can always leave" promise is architectural, not policy.

### 4.3 Repo layout

```
snipwise/
├─ go.work                        Go workspace
├─ Taskfile.yml                   task runner (dev, build, test, migrate, seed)
│
├─ agent/                         github.com/snipwise/agent      — desktop app
│  ├─ cmd/snipwise-agent/main.go
│  └─ internal/
│     ├─ app/                     lifecycle, wiring, single run loop
│     ├─ platform/                every OS call behind an interface
│     │  ├─ tray/  hotkey/  webview/  autostart/
│     │  └─ notify/  keychain/  updates/  foreground/
│     ├─ clipboard/               watcher · capture · classify · guards
│     ├─ store/                   SQLite (FTS5 + vectors), migrations, repos
│     ├─ sync/                    engine · oplog · fold · heads · blobs
│     │  ├─ transport/            ← the BlobStore interface
│     │  └─ localfs/ drive/ webdav/ s3/
│     ├─ crypto/                  KDF · seal · sign · recovery · rotate
│     ├─ ipc/                     Go ⇄ React bridge
│     ├─ search/                  query planner (FTS + vector + filters)
│     └─ convert/                 interface; TS-bridge impl initially
│
├─ services/
│  ├─ api/                        github.com/snipwise/api       — Docker
│  ├─ worker/                     github.com/snipwise/worker    — Docker
│  └─ sync-gw/                    github.com/snipwise/syncgw    — Docker, ph.3
│
├─ pkg/                           SHARED by agent AND services
│  ├─ op/                         op schema, canonical encoding, LWW merge
│  ├─ snipmodel/                  domain types — single source of truth
│  ├─ classify/                   MIME → SnipType
│  └─ proto/                      protobuf contracts → generates TS
│
├─ apps/
│  ├─ agent-ui/                   React — embedded in the agent webview
│  └─ console/                    Next.js — cloud console
│
├─ packages/
│  ├─ design-system/              tokens, primitives, type scale, motion
│  ├─ api-client/                 generated TS client (local + cloud transports)
│  └─ converters/                 31 converters — KEEP, pure logic, tested
│
├─ proto/                         Buf config + .proto sources
├─ infra/
│  ├─ docker/                     compose (api, worker, postgres, redis, minio)
│  └─ dockerfiles/                multi-stage builds
├─ docs/                          SYNC-PROTOCOL · SECURITY · adr/
└─ .github/workflows/             ci.yml · release.yml (GoReleaser)
```

`pkg/` being shared is the strongest structural argument for Go: **the agent and the
server are one codebase.** Op format and domain types cannot drift.

### 4.4 The capture path

The code that must never be wrong.

```
clipboard.Watch(ctx)                    event-driven on Windows · 1s poll macOS
  ↓ GUARD 1  data.Sensitive        → drop.  password managers mark this.
  ↓ GUARD 2  self-write?          → drop.  via Write()'s returned channel
  ↓ GUARD 3  identical hash?      → drop.
  ↓ GUARD 4  empty or over cap?   → drop.
  ↓ debounce 150ms + coalesce bursts   (Word fires 3–5 events per single copy)
  ↓ classify  MIME-aware:
  ↓          text/html · image/svg+xml · application/json · text/uri-list
  ↓ test build: normalize image → ≤1568px PNG; before release: WebP q0.82
  ↓ hash     SHA-256 → content-addressed, dedupes across devices for free
  ↓ store    one transaction: snip + FTS row + asset
  ↓ emit     push to UI (live insert, no refetch)
  ↓ oplog    append + schedule debounced flush
```

### 4.5 IPC bridge

Loopback HTTP + WebSocket on an **ephemeral port**, with a per-launch random token
injected into the webview. Never place the token in a URL that could be logged; validate
the `Origin` header; bind `127.0.0.1` only.

Chosen over an in-process `Bind` bridge because it is inspectable in devtools, works with
any webview implementation, supports streaming (live search-as-you-type, sync progress),
and — the real reason — **the same TypeScript client talks to both the local agent and the
cloud API.** One typed surface, two transports.

### 4.6 The `platform/` boundary

Every OS call sits behind an interface. This is load-bearing: it is what makes the one
immature dependency (`gogpu/systray` at v0.1.2) survivable. If it is abandoned, one file
changes. A direct `Shell_NotifyIconW` + `NSStatusItem` implementation is ~300 lines.

---

## 5. Sync Protocol

Full spec: `docs/SYNC-PROTOCOL.md`. Summary of the load-bearing decisions.

### 5.1 Ops

Ops are **immutable, append-only, and signed**.

```
OP
  id          ULID          sortable, device-local unique
  device_id   UUID          who wrote it
  lamport     u64           CAUSAL CLOCK — the only thing that orders operations
  ts          int64         display only. NEVER used for conflict resolution.
  kind        create|edit|trash|pin|move|rename
  entity      snip_id
  fields      { pinned: bool, folder_id, title, ... }    partial, per-field
  blob_ref    "sha256:ab12…"                            0..1, content-addressed
  sig         Ed25519(device_priv, canonical_bytes)
```

### 5.2 Conflict resolution

Per-field **last-writer-wins on `(lamport, device_id)`**.

Deterministic on every device, converges with no server, and is completely immune to
clock skew. Wall-clock time is never used for ordering. Deletes are tombstones, so
delete-wins and resurrection is an explicit event.

### 5.3 Why Ed25519

The server is an **untrusted relay**. It can **drop** ops (detected — a lamport gap is
visible) or **replay** them. It **cannot forge** one.

This is what lets us honestly claim *"we can't read or alter your clipboard history,"*
and it is the property that makes syncing clipboard data — which contains passwords,
API keys, and PII — legitimate at all.

### 5.4 Storage layout: immutable segments + a head pointer

Google Drive has no atomic append and slow, eventually-consistent listing. So we never
write per-snip files and never trust a fresh list.

```
appDataFolder/
├── heads/<device_id>.json            tiny: { lamport, latest_segment, seq, updated_at }
└── segments/<device_id>/<seq>.ndjson immutable, append-once, ~2–5MB, rolled
```

Each device is the **sole writer of its own namespace**. No contention, no locks, no
coordination. A syncing device:

1. Reads `heads/*` — **one small file per remote device** (no `files.list` at all)
2. For each head where `seq` > local high-water mark → fetch only the new segments
3. Folds ops into local SQLite — **idempotent by op `id`**
4. Writes its own new segments, then writes its own head **last** (the head is the
   commit marker, so a torn segment is invisible until its head lands)

**Sync cost is O(new bytes), not O(history).** A device offline for a month downloads one
month of ops. And the pattern works identically on Drive, WebDAV, S3, and a local folder,
because it only needs **GET, PUT, DELETE**.

**Blobs** (images) are separate and content-addressed by SHA-256 → deduped across all of
a user's devices for free, and uploaded only if not already present.

### 5.5 Search vs. privacy

The server indexes only **non-sensitive metadata** (type, timestamp, size, folder, device)
so it can power date/folder/type filters on the web console. **Full-text and semantic
search happen client-side**, after decryption — SQLite FTS5 in the agent, WebCrypto plus
an in-browser index in the console. The server never sees content, and search still feels
instant.

---

## 6. Cryptography

| Concern | Choice | Notes |
|---|---|---|
| KDF | **Argon2id** (`x/crypto/argon2`) | With a per-user salt, calibrated params |
| Content encryption | **XChaCha20-Poly1305** | Per-op nonce; 24-byte random |
| Signing | **Ed25519** | Per-device keypair; public key registered at pairing |
| Recovery | **24-word seed** | See below — highest-stakes UX in the product |
| Token storage | OS keychain | Win Credential Manager / macOS Keychain |

### 6.1 The recovery key is the biggest UX risk

A user who loses their seed **permanently loses their entire clipboard history**. There is
no reset, no support path, no backdoor — by design. This needs real design attention, a
tested enrolment flow, and honest confirmation copy. It is a phase-3 first-class
deliverable, not a settings toggle. Do not let it ship as an afterthought.

---

## 7. Data Model

### 7.1 Local — SQLite (per device, `modernc.org/sqlite`, FTS5)

| Table | Purpose |
|---|---|
| `snips` | id, type, title, content_text, content_hash, preview, folder_id, is_pinned, is_favorite, timestamps, deleted_at |
| `folders` | id, name, parent_id, color, icon, sort_order, timestamps, deleted_at |
| `snip_assets` | id, snip_id, asset_type, local_path, mime_type, size_bytes, width, height |
| `oplog` | op_id, device_id, lamport, kind, entity_id, payload, synced |
| `sync_state` | device_id, remote_head_seq, last_sync_at, last_error |
| `settings` | key/value |
| `conversions` | conversion history (re-runnable) |
| `snips_fts` | FTS5 virtual table over content + title |

### 7.2 Server — Postgres (metadata only)

| Table | Holds | Never holds |
|---|---|---|
| `users`, `sessions` | identity; hashed **rotating** refresh tokens; IP + UA | — |
| `devices` | public keys, OS, name, last_seen, revoked_at | — |
| `entitlements` | plan, max_devices, retention_days, max_bytes | — |
| `blobs` | hash, **byte_size**, provider, storage_key, refcount | plaintext |
| `ops_index` | op_id, entity_id, kind, lamport, **byte_size**, ciphertext ref | **plaintext** |
| `sync_heads` | per-device lamport + segment ref | — |
| `billing`, `usage_counters` | Stripe state, period usage | — |
| `orgs`, `vaults`, `audit_log` | phase 7 | — |

---

## 8. Storage Adapters

All adapters implement one `BlobStore` interface. The op format is identical across all
of them, so a user's data is portable when they change tier or provider.

| Provider | User's free quota | Our cost | API friction | Code | Ship |
|---|---|---|---|---|---|
| **Google Drive** `appDataFolder` | 15 GB (100 GB+ Google One) | **$0** | **Lowest** — `drive.appdata` is a **non-sensitive** scope | 1 adapter | **ph.3** |
| **Local folder / NAS** | unlimited | **$0** | Trivial | ~150 lines, no OAuth | **ph.1** |
| **WebDAV** → Nextcloud, pCloud, Box, Proton | 5–10 GB; **unlimited** self-hosted | **$0** | Medium — but free tiers often rate-limit | 1 adapter | ph.3.5 |
| **User's own S3** (R2/B2/Wasabi/MinIO/Spaces) | they pay the provider | **$0** | Low — one S3 SDK | 1 adapter | ph.3.5 |
| **Cloudflare R2** *(our paid tier)* | n/a | $0.015/GB-mo, **$0 egress** | Low | — | ph.5 |

**Rejected:** AWS S3 ($0.09/GB egress — 10× the bill for the same data) · OneDrive/MS
Graph (Azure AD app registration + consent review, not worth it for v1) · iCloud (no public
third-party API exists) · Dropbox (2 GB free is far too small for image-heavy history).

### 8.1 Adapter sequencing

Develop the sync protocol against the **cheapest possible harness** — a local folder. No
OAuth, no rate limits, no eventual consistency. Google Drive is the *most hostile* provider
(gradual list consistency, the "invalid parent folder" error, no atomic rename, rate limits
requiring truncated exponential backoff, user-wipeable hidden data), so proving the
protocol there proves it everywhere. WebDAV and S3 are strictly easier: atomic PUT, strong
read-after-write, plain GET/PUT/DELETE.

The local-folder adapter earns its place three times: dev/CI test harness, first sync
release, and the proof of the "you can always take your data and leave" claim.

---

## 9. SaaS Model

### 9.1 The honest enforcement boundary

Because ops go to the user's own storage, **the server cannot hard-enforce a byte limit.**
It never sees the bytes. Any product claiming otherwise is lying. Design around it:

| | Enforcement | Honest? |
|---|---|---|
| **Free (BYO storage)** | Client-side soft cap, honor system | ✅ Fine — **our cost of abuse is exactly $0** |
| **Paid managed storage** | Server issues short-lived, scoped credentials for direct device ↔ object-store transfer; object-store usage is metered | ✅ Hard storage enforcement through provider usage, without proxying clipboard bytes |

So the **hard** meters are the two the server can bill on without decrypting anything:
**device count** and **retention window**. The byte ceiling is a client-side nudge on the
free tier. A paid managed-storage quota can be enforced through the storage provider's
usage and scoped access, without routing user bytes through our server.

### 9.2 Tiers

| | **Free** | **Pro** — $4/mo or $39 lifetime | **Teams** — $8/user/mo |
|---|---|---|---|
| `Win+V` popup, unlimited **local** snips | ✅ | ✅ | ✅ |
| All 31 converters | ✅ | ✅ | ✅ |
| Devices | **1** | Unlimited | Unlimited |
| Cloud sync, E2EE | **30-day retention** | Unlimited | Shared vaults |
| History | 30 days | Unlimited | Policy-driven |
| Storage used | **User's own** (Drive / WebDAV / local) | Our R2 **or** theirs | Our R2 **or** theirs |
| AI actions | — | ✅ | ✅ |
| Local semantic search | — | ✅ | ✅ |
| SSO, audit log, retention policy | — | — | ✅ |
| **Our cost** | User bytes in their storage; control-plane costs remain | Storage, operations, control plane, support | Storage, operations, control plane, support |

*Folder limits appear in the UI as a friendly free-tier affordance, but the enforced meters
are devices + retention + bytes. Folder count is a poor proxy for value and cannot be
verified under E2EE.*

### 9.3 What actually sells

1. **The habit.** Owning `Win+V` is worth more than any feature. This is why the free tier
   must never be annoying — it *is* the acquisition engine.
2. **The compliance angle is where the B2B money is.** Clipboard history is a known DLP
   leak surface; people paste credentials and PII into chat constantly. "Shared clipboard
   vault with retention + immutable audit log" sells to security teams at 5–10× consumer ARPU.
3. **User-owned storage avoids paying for their bytes.** Identity, operations,
   support, and payment costs must still be measured before claiming a margin.

### 9.4 Technical moat

- **Format fidelity** — rich text, images, and file lists round-trip correctly. Most
  clipboard managers mangle these.
- **Local semantic search** — embeddings computed on-device; index synced E2EE. Private
  *and* fast.
- **The action layer** — summarize / translate / extract structured data / explain-this-error
  / snippet→code, over the user's choice of model, with BYO key.
- **Honest transport choice** — Drive *or* your own storage, same data, exportable.
  Nobody else lets you leave.

**Prior art to be aware of:** `midgard` (Changkun Ou's project, built on this clipboard
library) does cross-machine clipboard sync; Maccy, Paste, and Raycast exist. Our defensible
ground is **E2EE + local-first + compliance**, not "we sync clipboards."

---

## 10. Security Model

| Threat | Mitigation |
|---|---|
| Server reads clipboard | E2EE (XChaCha20-Poly1305). Ciphertext only. |
| Server forges/tampers | Ed25519 per-op signing, verified on fold. Drops → visible lamport gaps. |
| Server refuses to sync | Ops are self-verifying; export/import your own op log. No lock-in. |
| **Passwords captured** | `Data.Sensitive` reads password-manager marks (macOS `org.nspasteboard.ConcealedType`, Windows `ExcludeClipboardContentFromMonitorProcessing`, KeePassXC hint) → never stored, never uploaded. **Hard requirement in phase 1.** |
| Lost encryption key | 24-word recovery seed. **See §6.1 — highest-stakes UX.** |
| Stolen device token | 15-min access token + rotating hashed refresh token, per-device revoke. Sessions track IP+UA for compromise detection. |
| Agent runs privileged | **Per-user session only. Never a Windows Service** — Session 0 has a clipboard the user never sees. |
| Stolen local DB | Optional app-level envelope encryption; OS keychain for tokens. |
| **Clipboard-within-clipboard** | `Write()`'s returned channel suppresses capture of our own writes. |

### 10.1 Security principles (from the original brief — unchanged)

- No cloud upload unless the user enables sync
- No account required for core use
- Clipboard content never leaves the machine
- No logging of snip content
- Sync payloads encrypted before upload
- OAuth tokens in the OS keychain
- Minimum Drive permissions — `appDataFolder` only, never full Drive access

---

## 11. Tech Stack

| Concern | Choice | Rejected alternative |
|---|---|---|
| Language | **Go 1.25+** | Rust — pivot decision |
| Clipboard | `golang.design/x/clipboard` **v0.11.0** | cgo-dependent variants; polling watchers |
| Tray | `gogpu/systray` v0.1.2 ⚠️ | `getlantern/systray` (requires cgo) |
| Local DB | `modernc.org/sqlite` + FTS5 | `mattn/go-sqlite3` (cgo) |
| Server DB | Postgres 16 locally; Neon Postgres 18 in cloud development + `pgx/v5` + **`sqlc`** + **Atlas** | GORM (runtime errors), ent (overkill) |
| HTTP | **`chi` v5** | Gin / Echo / Fiber — heavier, more opinions |
| Crypto | `x/crypto/argon2`, `chacha20poly1305`, `ed25519` | — |
| S3 | `aws-sdk-go-v2` (endpoint override) | per-vendor SDKs |
| WebDAV | stdlib `net/http` | — |
| Drive | `google.golang.org/api/drive/v3` | — |
| Contracts | **Buf / protobuf** | hand-maintained `shared-types` |
| Logging | `log/slog` | — |
| Tests | `testify` · `golangci-lint` · `Task` | — |
| Desktop UI | **Embedded webview in the Go agent** | Wails (macOS main-thread conflict), Electron/Tauri shell (2nd process) |
| Cloud UI | **Next.js** | — |
| Converters | **TypeScript** (phase-gated) | Go port — deferred, see §14 |
| Money / email / obs | Stripe · Resend · Sentry · PostHog | — |
| Distribution | **GoReleaser** | — |

**Why embedded webview, not Wails:** on macOS, both Wails and any systray library want the
`NSApp` main thread. For an always-on tray agent that is a real conflict. Owning the
process and hosting the webview ourselves gives full control of the hotkey→UI path.

---

## 12. Roadmap

| Phase | Ships | Gate |
|---|---|---|
| **0** Foundation | Cleanup · `git init` · `go.work` · CI · Docker · `pkg/op` v1 | `task dev` up, migrations run, CI green |
| **1** Agent core | Tray · hotkey · watcher · MIME classify · **Sensitive guard** · SQLite+FTS5 · popup shell · `localfs` adapter | Registered hotkey opens dock offline on Windows; hotkey→visible <100ms; test `Win+V` compatibility |
| **2** Platform parity | macOS `.app` + `LSUIElement` · codesign + notarize · installers · auto-update | Signed builds from CI on both OSes |
| **3** Sync | E2EE + recovery key · Ed25519 · LWW fold · head-pointer protocol · **Drive adapter** | 2 devices converge · offline-30-days works · **serverless** |
| **4** SaaS | `api` (chi/sqlc/pgx/atlas) · auth/sessions/tokens · entitlements · **console** | Sign up → pair agent → sync |
| **5** Revenue | Validate pricing and unit costs · Stripe · Free/Pro gates · direct scoped R2 access | Paid flow works end-to-end without a server data path |
| **6** Moat | WebDAV + user-S3 · local semantic search · AI actions · recipes | 50k snips, search <100ms, local |
| **7** Teams | Orgs · shared vaults · audit log · retention · SSO | First design partner onboarded |

### 12.1 Known risks

| Risk | Mitigation |
|---|---|
| `gogpu/systray` is v0.1.2 and may stall | Behind `platform/tray`. Direct `Shell_NotifyIconW` + `NSStatusItem` is ~300 lines. |
| Recovery-key UX causes data loss | First-class phase-3 deliverable with tested enrolment and honest copy. |
| Drive eventual consistency / API quirks | Head-pointer protocol removes `files.list` from the hot path. Exported exponential backoff. |
| Image bytes dominate storage cost | Downscale to ≤1568px WebP at capture time (10–20× reduction). Ship in phase 1, not phase 6. |

---

## 13. Repo Cleanup Manifest

Current state: **8.29 GB, of which 8.01 GB is Rust build artifacts.** Real source is ~0.3 MB.

| Action | Path | Notes |
|---|---|---|
| **DELETE** | `apps/desktop/src-tauri/` | 8.01 GB. Entire Rust backend + `target/`. |
| **DELETE** | `apps/desktop/src/` | All component markup. **142 hardcoded `gray-*`/`violet-*` classes** across 18 files; three conflicting design systems; duplicated `SnipCard`/`ClipboardCard` and `ConversionModal`/`ConversionPanel`. Greenfield rewrite. |
| **DELETE** | `package-lock.json` | Superseded by `bun.lock` (see §13.0) |
| **DELETE** | root `vite` dependency | Wrong major (v8 vs desktop's v5); root Vite is not a thing |
| **KEEP** | `packages/converters/` | 31 converters + `bun:test`. Pure logic, UI-independent. **The most valuable file set in the repo.** |
| **KEEP (as reference)** | `docs/DESIGN-SYSTEM.md` | Input, not a contract. Has mojibake and lists uninstalled fonts. |
| **MINE** | `apps/desktop/src/styles/globals.css` | The `@theme` token pattern is right; the dark palette is raw material. |
| **REWRITE** | `docs/ARCHITECTURE.md` | Describes the Rust system |
| **REWRITE** | `infra/docker/docker-compose.yml` | Drop `floci`; add minio, real services |
| **KEEP as roadmap** | `services/*/README.md` | Becomes the real Go services |
| **REPLACE** | `packages/shared-types/` | Generated from protobuf |
| **REINSTALL** | `node_modules/` | Broken — `node_modules/vite/package.json` unreadable |
| **GITIGNORE** | `graphify-out/` | Tooling artifact, 1.8 MB |
| **ADD** | `git init` | Done. Baseline commit `3c78d33`, branch `legacy/ui`, tag `pre-pivot`. |
| **ADD** | `.gitignore` | `target/`, `node_modules/`, `graphify-out/`, `dist/`, `.env`, `*.db` |
| **ADD** | `go.work`, `Taskfile.yml`, `buf.yaml`, `.env.example` | — |
| **ADD** | `.github/workflows/{ci,release}.yml` | GoReleaser |
| **ADD** | `infra/dockerfiles/` | Multi-stage |

**Result: 8.29 GB → ~1 MB of real source, on a clean monorepo with version control.**

### 13.0 Executed, with one deviation worth recording

Phase 0 is done. The table above is the original plan; what actually happened
differs in one respect that matters:

> **The old Tauri app was not deleted outright.** A baseline commit
> (`3c78d33`, tagged `pre-pivot`) was taken on `main` first, and the pre-pivot
> tree was preserved on the branch **`legacy/ui`**. The 18 Rust source files and
> 41 UI files are recoverable there. Deleting first and hoping git had them was
> not a risk worth taking with the only copy of the domain model.

Other corrections to the plan as written:

- The plan assumed pnpm. The whole TypeScript workspace is **Bun** now
  (`bun@1.4.0`, `bun:test`), so `pnpm-lock.yaml` and `.npmrc` went as well as
  `package-lock.json`. `bun.lock` is the only JS lockfile.
- The plan said to rewrite `services/*/README.md` into Go services. They were
  left alone; the new services are `services/{api,worker,sync-gw}`.
- The plan did not mention `packages/shared-types` being replaced by generated
  protobuf. It was deleted, per the architecture.

Verified before this was called complete: `task build`, `task vet`, `task test`
(5 Go modules + 16 Bun tests), `task lint` (gofmt + golangci-lint clean across
all 5 modules + `tsc`), `task compose:config`, both Docker images build, the
initial migration applies to a clean Postgres 16, and the api/worker containers
serve with zero restarts.

### 13.1 What survives, and why it's worth more than the code

- `packages/converters/` — 31 tested converters, zero UI dependency
- The **domain model** (snips, folders, assets, conversions, settings, type detection),
  already validated by the Rust backend
- Component **behaviour** specs (search debounce, filter tabs, category grouping, folder
  CRUD flows) — read as requirements, then rewrite

---

## 14. Decisions Log

### 14.1 Decided — do not revisit without discussion

| # | Decision |
|---|---|
| 1 | Go for the agent **and** the services; one shared `pkg/` |
| 2 | Embedded webview hosted by the Go agent (not Wails, not a shell process) |
| 3 | Next.js is the **cloud console only** — never the desktop app |
| 4 | Server is a **control plane**, not a data plane; never proxy user data |
| 5 | **Mandatory E2EE** (XChaCha20-Poly1305) + Ed25519 op signing |
| 6 | **Freemium + Pro + Teams pricing are hypotheses** ($4/mo · $39 lifetime · $8/user Teams were initial ideas). Validate willingness to pay and total unit costs before sale; revisit the lifetime offer before managed-storage access is sold. |
| 7 | **Converters stay in TypeScript** initially; Go port deferred and not planned |
| 8 | Free tier = **user's own storage** (Drive `appDataFolder` first) |
| 9 | Adapter order: `localfs` (ph.1) → `drive` (ph.3) → `webdav` + `s3` (ph.3.5) |
| 10 | Greenfield UI — all current component markup discarded |
| 11 | Immutable-segment + head-pointer sync protocol |
| 12 | Own our auth; no hosted-auth dependency |
| 13 | Enforced free-tier meters are **devices + retention** (server-visible), not folders |
| 14 | `packages/design-system/` shared by both UIs; pages are separate apps |
| 15 | Desktop UI uses two independent embedded windows: a hotkey-triggered, borderless quick dock that can be dragged or snapped to the top or bottom of the screen, and a Dashboard with a themed custom titlebar. The dock stays a fixed size while browsing clips, so captures cannot move its controls; conversion temporarily expands that same dock on its current monitor and restores its exact prior rectangle when closed. The separate Dashboard gives organization enough room without changing the fast hotkey surface. The owner restored drag and top/bottom placement after testing the fixed top dock; the dock retains fixed dimensions while browsing so capture changes do not shift its controls. The light theme uses white and quiet neutrals, and the dark theme uses near-black charcoal surfaces without a purple cast, following the owner's October 2026 revision. Clip cards use one compact geometry with neutral surfaces and quiet 1px outlines in both themes. Category color is a hint in icons, tags, and faint preview tints; hover shadows are soft and restrained. The quick dock uses small neutral cards, faint preview tints, a quiet selection outline, and borderless icon actions for fast clipboard work. All UI type is Bricolage Grotesque — sidebar, headings, cards, dialogs — with a strict scale (section labels 13.5px/700, nav items 14px/550, card preview text regular 400, never semibold body copy) and no all-caps eyebrows or tags; the dashboard eyebrow reads "Snipwise / Dashboard" in normal case. Instrument Serif is unused pending a brand review. The SnipWise wordmark is locally bundled Bricolage Grotesque at 740 weight (neutral light ink in dark, theme ink in light), set on a clean outline-clipboard mark with a fixed square aspect so it never stretches. The brand mark is an outline clipboard that follows theme ink. Tailwind CSS is available globally in the embedded React app. The dashboard supports folders through a creation dialog, per-clip labels shown in card headers, a resizable sidebar, custom source/folder menus, and a detail panel shown only after card selection. Authentic source-app marks are bundled locally for offline display; future native capture metadata will identify the actual source app before a badge can claim it. The native agent shows a small, non-activating, content-free Windows notification after a guarded, committed capture or a guard-approved repeat of the newest stored clip when both windows are hidden; legacy tray balloons were not reliably visible in testing. The quick dock exposes only Pin on each card; Favorite uses a heart in the dock filter and actions menu, while Dashboard cards retain Pin and heart quick actions. Rename, Move, and Delete stay in clip menus. User-set names appear on each card and remain searchable. This preserves the `Win+V` habit and desktop offline behavior while giving organization and conversion room in the dashboard. Owner supplied visual and feature references and corrected the UI slices in October 2026. |
| 16 | **Owner-approved sequence (2026-10-16): desktop habit → encrypted personal sync → paid convenience → teams.** All captures stay local and private by default. Future publication of a clip or folder to another person or shared vault requires a distinct user-initiated flow with a clear recipient, scope, and revocation path. The owner-requested nearby transfer in row 51 is an explicit one-time-copy exception: it can be cancelled before local commit, but a received copy cannot be recalled; shared-vault access remains subject to revocation design. Google Drive `appDataFolder` is for one user's devices, not team sharing. Test `Win+V` compatibility and use a configurable fallback where Windows reserves the chord. Pricing above is a hypothesis; validate demand and full costs before sale. `docs/PRODUCT-ENGINEERING-PLAN.md` records gates and sequencing. |
| 17 | The Windows Phase 1 test build saves screenshot clipboard images as bounded PNG assets in the same SQLite transaction as the snip, with authenticated local preview and native clipboard restore. This is an interim implementation of §4.4: it makes capture functional without a new image codec in the portable CGO-free build. Replace PNG with ≤1568px WebP q0.82 and measure encoder latency and bundle size before release. The local loopback asset endpoint remains an agent-internal read path, never a cloud-server data path. |
| 18 | The quick dock's native message loop remains resident when the user closes its window; only the explicit tray Quit command ends the agent. Dashboard Close destroys only the independent Dashboard WebView and message loop, so either window can stay open while the other closes. The process declares per-monitor DPI awareness before creating windows to avoid Windows bitmap scaling of text. The owner-supplied `snipwise.png` is the local source for the theme-colored UI mark and tray icon. A compact bottom-center, non-activating native toast with a short, soft bundled click reports guarded, committed captures and guard-approved repeats of the newest stored clip while both windows are hidden; repeats never create another row. A Windows clipboard-sequence reconciliation pass retries reads that another app temporarily blocks without bypassing the Sensitive check. The borderless Dashboard fills the monitor work area, preserving the taskbar. Dock conversion expands the existing dock to show the selected clip in place and restores its saved bounds on close, leaving the Dashboard untouched; native QR/image copy uses the authenticated local clipboard bridge. The dock filters All/Pinned/Favorites and folders, while both surfaces search labels through their search field. Pinned then favorite clips sort ahead of recent history. The rename action persists a bounded title in SQLite and updates local full-text search; image export runs in the existing TypeScript converter registry. These behaviors keep the hotkey path offline, the windows independent, and capture feedback free of clipboard content. |

| 19 | Device-local preferences are stored in the agent's SQLite database: light/dark/system theme, a validated global hotkey, history retention, and start-at-login. The Windows hotkey is changed on its owning message-loop thread and the previous binding survives a failed claim. Start-at-login uses the current user's `Run` entry with a hidden dock, never a service. Automatic history cleanup defaults to Never; 1 month, 6 months, and 1 year remove expired ordinary clips and orphan image assets at selection, startup, and daily, while pinned and favorite clips remain. This keeps the default lossless and local-first, preserves the user's explicit keeps, and makes capture available when the windows are closed. The dock snaps within its current monitor work area and the Dashboard uses borderless work-area sizing to avoid a taskbar-covering window. |

| 20 | **Supaste-parity sequencing (2026-10-18, owner-approved):** build order is drag-out quick access (images first) → find-by-app/type source capture → folder/category completion; then a proposed (not yet approved) Win+V first-run history import. Native drag-out is implemented as a host-initiated OLE drag source behind `agent/internal/platform/` because WebView2 offers no compliant content drag-out. Inline text shortcuts (`;trigger`) are **deferred out of the beta**: they require a global keyboard hook, which the product plan's avoid-list excludes; a design document with secure-field abstention, kill switch, and zero keystroke logging must be owner-approved before any hook code, and that approval amends the avoid-list and this log in the same change. The companion plan lives in `docs/SUPASTE-PARITY-PLAN.md`; `docs/firstplan_supaste.md` is superseded for the rows this plan implements. |
| 21 | **Drag-out rollback after owner testing (2026-10-18):** the host OLE path from row 20 prevented drag previews and external drops on the owner's Windows setup, despite COM unit tests. Restore the browser `draggable` card path used by the earlier working portable build on both dock and dashboard. Image drags offer the saved PNG file and an HTML image; receiving apps may choose a filename, a file import, or rendered content. The OLE implementation remains isolated behind `agent/internal/platform/` but is not invoked by the UI until a real window-to-app drag test proves it works. This prioritizes the owner's verified ability to drag every clip over an unverified native preview. |
| 22 | **Neon control-plane development database (2026-10-24, owner-approved):** use the `SnipWise` Neon project in Singapore for Postgres metadata, with migrations applied to an isolated `development` branch. The owner chose to keep the project on Postgres 18 after creation; local Docker remains Postgres 16. Test migrations and API behavior on both versions before choosing the production major version. SnipWise still owns auth, and user clipboard bytes still travel only through E2EE device-to-storage sync; Neon Auth, Object Storage, Functions, and the Data API are not part of this decision. See `docs/NEON-SETUP.md`. |
| 23 | **Windows sync test draft (2026-10-25, owner-approved):** bring account login, personal Google Drive sync, and the draggable pixel companion into the first Windows test bundle. The SnipWise Go API owns password sessions and device registration in Neon Postgres; device enrollment requires a 24-word recovery phrase and signed proof, so password login alone cannot recover the vault. The agent stores device secrets and Google tokens in Windows Credential Manager and sends signed, XChaCha20-Poly1305-encrypted ops and image blobs directly to the user's Drive `appDataFolder`. Folder changes and labels extend the shared `pkg/op` canonical format; old seven-field snip ops remain readable. Sync is opt-in, manual or background, with explicit entire-library and whole-folder actions. The pal runs in the interactive user's session, reacts only after guarded capture, and its toast has no clip content. These additions preserve offline capture and the server's control-plane boundary. The local API and Neon `development` branch are for owner testing; public hosting and live Drive consent remain release gates. See `docs/SYNC-PROTOCOL.md` and `docs/WINDOWS-TEST-BUILD.md`. |
| 24 | **One Google browser consent for test login and Drive (2026-10-25):** request `openid email drive.appdata` through the existing Desktop OAuth client. The agent gives only the Google ID token to the Go control plane, which validates it and maps the stable Google subject to a SnipWise user; Google's Drive refresh token stays in Windows Credential Manager. New vaults still require a locally generated recovery phrase. An already signed-in, registered password account may connect Drive through a Google browser consent; the API requires the matching verified email and a recovery-key signature before linking it to that vault. The Desktop OAuth client secret stays in the user's protected Windows profile and out of the bundle. SnipWise still owns sessions, device enrollment, and entitlements. This avoids migrating the already working Go auth service to Neon Managed Better Auth solely for social sign-in while preserving the control-plane and E2EE boundaries. Revisit a managed identity provider when the public multi-platform API is designed. |
| 25 | **Drag-out, verified with real mouse input (2026-10-25):** Text, code, colors and links leave the dock and Dashboard as browser drags. Images use a native drag handle: when the pointer rests on an image preview, the page asks the host to place a nearly invisible, topmost layered window over it, so the press lands on a window SnipWise owns and DoDragDrop runs the normal Windows loop with PNG, DIB/DIBV5 and a real `.png` file (`CF_HDROP`, named after the clip). A press that does not move is handed back to the page as a click or double-click. A real drag from both surfaces delivered exactly one `image/png` file to an Edge page and a file to Explorer; browser-only `DownloadURL` drags never reached web pages. Three bugs had kept the OLE source from ever working and are now covered by tests: a wrong `IID_IDataObject`, DRAGDROP result codes shifted by one (GiveFeedback's 'default cursors' answer read as 'drop', ending every drag on its first poll), and a `CF_HDROP` list that was not double-null terminated. *Paste on pick:* opening the dock records the app in front; Enter or a double-click restores the clip through the guarded path, refocuses that app and sends Ctrl+V, like Win+V (device setting `paste_on_pick`, schema v8, default on). *Black Dashboard:* WebView2 starts with `--disable-features=CalculateNativeWinOcclusion`, because Chromium judged the Dashboard covered when the pal's layered window closed. *Notices and pal:* the pal speaks a content-free notice on every guarded capture (the bottom toast is the fallback when the pal is off and the windows are hidden), shows pixel emotes (sparkle on save, '!' on an already-saved copy, a heart on click, z's when idle), and rests wherever it is dropped: near the top it hangs on a string as long as the drop depth (18–220 DIPs), near the bottom it sits, elsewhere it floats. Placements are stored as `sit:`/`hang:`/`free:` strings; the old corner names stay valid. |
| 26 | **Beta product shape (2026-10-25):** (a) *UI:* the owner rejected a Segoe-based redesign, so the earlier interface is kept (Bricolage Grotesque, layout, card buttons, dock). Only its look changed, after the owner's reference: grid cards are a white face resting on a pastel base in the clip-type color, with pill labels and the saved time on the base; the redundant eyebrow and sidebar blurb are gone and scrollbars are thin. (b) *Sync everywhere:* sync runs for the library (title-bar pill with last sync, pending count and failures), one folder, or one clip (card menu and detail panel); a clip run also uploads its folder. `GET /v1/sync/status` drives the pill. No server data path is added. (c) *Shipping:* release builds bake the hosted API URL and Google Desktop OAuth client in with `-ldflags -X` (`scripts/package-windows-release.sh`); the bundled local API starts only for a loopback API URL. The API honours `PORT`, rate-limits unauthenticated auth routes per client, trusts a client-IP header only when configured, and its readiness check fails with the missing tables when migrations were not applied, so the app shows that instead of 'account unavailable'. (d) *Migrations apply themselves:* Atlas still authors and checks migrations in `infra/atlas/migrations`, but the API embeds byte-identical copies (a test enforces it) and applies pending ones at startup under a Postgres advisory lock, recording them in `snipwise_schema_migrations` and adopting any Atlas history; `SNIPWISE_AUTO_MIGRATE=0` turns this off. The agent supervises the bundled local API (starts it and restarts it within a minute if it stops), so after first-time setup the test build runs from `SnipWise.exe` alone. See `docs/SHIPPING.md`. |
| 27 | **Shared drag cue and local sync activity (2026-10-26):** after the owner requested the image drag's green copy-plus behavior for every clip, the existing native preview handle also covers text, code, links and colors. The host's OLE source already supports their text or URL payloads; browser drags remain available from the rest of each card. This reuses the Windows path that was verified for images in row 25, without adding a clipboard or network step to the drag. Dashboard sync activity records per-run clip and folder names and counts in the agent's local SQLite database, with a distinct pending-upload count and paged item names derived from the local read model and outbox. The mascot and Dashboard report only counts and status in live sync notices. No item titles travel to the control plane, and idle automatic checks update the last-check time without filling the history list. Each new Dashboard window receives the executable's embedded black clipboard icon and an explicit app-window taskbar style because WebView2's default icon did not reliably survive closing and reopening that window. Live cross-app drag and taskbar behavior still require owner testing on Windows. |
| 28 | **Compact Dashboard cards (2026-10-26):** the owner approved the fourth ticket-hover preview to replace the pastel card base in row 26. Dashboard grid cards keep the existing type icons and Pin, Favorite, More, Convert and Copy actions, plus labels, source, folder and saved time. Their neutral face lifts slightly over a subtle type-colored plate on hover, with reduced-motion support; the quick dock and list view retain their own compact geometry. Image previews fit the full image without cropping, over a quiet blurred backdrop so unusual aspect ratios still look intentional. This changes presentation only and adds no sync or server data path. |
| 29 | **Left image preview and deliberate drops (2026-10-26):** after reviewing the compact cards in the Windows build, the owner asked for image thumbnails on the left, with their natural proportions and a quiet tint from the image type color. This supersedes row 28's full-width blurred image backdrop while keeping the small hover lift and all card actions. A native OLE drag now starts only while its mouse button remains held and completes only after a drop target reports an accepted copy effect; a release over no target cancels. The embedded UI prevents default drops outside its explicit folder targets so an accidental release cannot navigate it to a dragged link or image. This stays within the existing platform drag boundary and does not touch clipboard capture or sync. |
| 30 | **One left preview pattern for every Dashboard grid card (2026-10-26):** the owner rejected giving only image cards a tinted left box. Text, code, link, color and image cards now all use the same narrow preview panel, lightly tinted by their own clip type, with title and labels beside it. Link previews keep the hostname and route visible. Image content sits on a neutral inner mat at natural proportions, so the type tint frames the preview without covering the image. The existing actions, footer, small hover lift, quick dock and list view remain as before. |
| 31 | **Fixed card bounds and clipped previews (2026-10-26):** the owner rejected the full-looking left previews and the bottom strip in row 30. Dashboard grid cards have one fixed 340 × 184 px desktop size; previews show only the content that fits, and images crop inside a neutral inner frame. Source, time, folder, Convert and Copy remain available beside the preview without a full-width footer border. In light mode the card face is slightly off-white against the page; dark mode retains its charcoal surface. Narrow layouts allow the card width to shrink with the grid. The quick dock and list view are unaffected. |
| 32 | **Nested folders and owner-approved inline text shortcuts (2026-10-26):** local folders already had `parent_id` and signed folder ops already carried parent IDs, but the UI/IPC flattened them. Expose the parent in the generated local protobuf contract, show an indented tree in the sidebar and move menus, and include descendants plus ancestor metadata when syncing a folder. The conversion Preview centers its content and dark cards use a slightly lighter charcoal face. After reviewing `docs/INLINE-SHORTCUTS-DESIGN.md`, the owner approved the Windows inline shortcut hook exception to row 20's deferral and the beta avoid-list. The local test build adds device-local, opt-in `;alias` expansion for text/code clips behind `agent/internal/platform/`; the bounded hook callback never reads SQLite or clip content, and a worker checks the focused UIA control, native password style, foreground app, and input desktop before SendInput. Password managers and user-excluded apps are skipped, injected keys are ignored, the tray can pause the hook, and sign-out stops it. This first build expands on Space only: Tab/Enter can move focus before the worker verifies the target. App compatibility, single-step Undo, secure-field behavior and rapid typing still need hands-on Windows validation before a public release. No network call or server data path is added. |
| 33 | **Inline shortcuts for every clip and dashboard layout correction (2026-10-26):** owner testing found `;alias` did not expand in ordinary apps and requested all clip types. Queue expansion when the Space key is released, after the delimiter reaches the target; keep focus, UIA password, app exclusions, desktop and injected-key guards. Text/code/link/color insert text, while images use the existing self-write clipboard restore and Ctrl+V in an image-capable target. Image expansion therefore replaces the current clipboard item; the UI says so. This is a local Windows test feature pending physical-key testing, secure-field checks, app compatibility and Undo validation. Dock More closes on outside click or Escape. Nested folder rows keep icon, name and check aligned, and the dashboard grid fills available width with off-white light card faces while preserving fixed card height and clipped previews. |
| 34 | **Ordered inline groups and a dedicated settings page (2026-10-26):** one `;alias` may refer to up to five existing clips in an owner-chosen order. Text, code, links and colors are inserted as text with spaces; images are pasted individually, using the guarded clipboard restore path. The owner clip remains in the group, and deletion of any member removes the group rather than silently inserting a partial result. Settings lists, edits, reorders and removes local aliases. Rich browser editors that expose a focused, enabled, non-password UI Automation element with ARIA `textbox` or `searchbox` may expand; unverifiable fields still abstain. This broadens app compatibility for the Windows test but does not promise every Gmail, YouTube or WhatsApp editor until physical-key and secure-field tests pass. Alias definitions remain device-local for this test: the v1 signed op's eight presence bits are occupied, so syncing alias names and ordered references requires an explicitly versioned canonical op change with cross-device convergence tests. Clip content and folders continue to sync without an alias data path through the server. |
| 35 | **Visible clip choices and cautious rich-editor expansion (2026-10-26):** owner screenshots showed indistinguishable `Screenshot · image` choices, a doubled shortcut-name focus ring, and light cards/settings panels blending into the page. Replace native shortcut clip selects with searchable thumbnail rows that show actual saved image previews or type previews, and show small ordered thumbnails in Settings. Use a single focus ring, neutral grey off-white light surfaces, and more visible borders without changing dark theme or compact card geometry. Instagram and WhatsApp Web did not expand while Docs and Gmail did on the owner's PC. A Windows-only worker may now inspect up to three UI Automation ancestors when focus is on a generic Text/Custom/Group/Pane child; only an enabled, focusable, non-password `textbox` or `searchbox` parent qualifies. Button-like children, unknown ancestry, secure desktops, password fields and existing capture guards remain excluded. This is a compatibility attempt requiring physical-key tests in those apps and password/Undo regression checks before any universal-support claim. |
| 36 | **Desktop composer focus compatibility and release preparation (2026-10-26):** owner testing found LinkedIn post, WhatsApp Desktop and Discord Desktop still did not expand. A top-level window's thread may differ from the foreground input thread, so the Windows hook and worker now ask `GetGUIThreadInfo(0)` for the actual focused control. A generic focused child may inherit editability from an enabled, focusable, non-password UIA Edit ancestor within the existing three-level limit, as well as an ARIA textbox/searchbox ancestor. A generic Document ancestor alone does not qualify because it can represent a read-only page. Existing secure-desktop, password-manager, excluded-app, focus-change, unknown-field and capture guards remain. Settings exposes only hook state, eligibility reason codes and aggregate counts to make physical-key testing conclusive without logging aliases, clip content or app titles. This remains an opt-in Windows test feature; a sent-input count does not prove a target accepted an edit or that one Undo restores it. Local release scripts may prepare a per-user installer and checksums but never publish; the existing tag-triggered GitHub workflow must be reviewed separately before any tag push because it currently auto-publishes incomplete artifacts. |
| 37 | **Verified MSAA text fallback for desktop editors (2026-10-27):** owner testing found WhatsApp Desktop, Obsidian and Antigravity IDE still miss inline expansion. Chromium/Electron providers can expose a generic UI Automation child while the actual focused edit role is available only through the Windows LegacyIAccessible pattern. The worker may accept a focused `ROLE_SYSTEM_TEXT` element only when MSAA explicitly reports focused and focusable and excludes protected, read-only, hidden and unavailable states; all existing desktop, process, native password, UIA password, exclusion, focus-change and injected-key guards remain. A generic focused child no longer has to claim it is keyboard-focusable when a verified parent editor does. Walk at most six generic, enabled, non-password ancestors to reach a verified Edit, ARIA textbox/searchbox or safe MSAA text role, stopping at button-like and other unknown kinds. This broadens compatibility without accepting unknown fields. Elevated apps, secure fields, unsupported accessibility providers and editors that reject `SendInput` can still abstain; hands-on Windows typing and Undo tests remain required before claiming support in a specific app. |
| 38 | **HWND-rooted MSAA focus verification (2026-10-27):** the owner's latest WhatsApp test incremented the match count but reported `field_not_verified`, proving the trigger matched and the accessibility gate rejected its editor. A focused UIA node can omit its own text role and LegacyIAccessible pattern even when the focused HWND's MSAA client object exposes the actual focused text child. On Windows amd64, after UIA confirms the focused element is enabled and non-password, query `AccessibleObjectFromWindow` for that exact focused HWND and `get_accFocus`; accept only a focused, focusable `ROLE_SYSTEM_TEXT` child whose state is neither protected, read-only, hidden nor unavailable. UIA focusability and control-type getters may fail without vetoing this independently verified MSAA role; UIA password and enabled getters must still succeed. All existing process, secure-desktop, native password, exclusion, focus-change, injected-key and capture guards remain. Other Windows architectures retain the prior UIA path until their COM calling convention is implemented and verified. This is a local test change, with WhatsApp and Antigravity behavior and Undo still requiring owner validation. |
| 39 | **Explicit writable text pattern and actionable local reasons (2026-10-27):** owner testing of row 38's actual build still yielded two matches and zero sends in both WhatsApp Desktop and Antigravity. The worker may also qualify a UIA-focused, focusable, enabled, non-password element or ancestor only when it exposes both TextPattern and a ValuePattern whose `CurrentIsReadOnly` is false. The MSAA focus query checks both the focused child HWND and the same foreground app window, because some desktop editors expose the accessibility client at the latter. No generic pane or unknown field becomes eligible solely by app name. Settings distinguishes missing UIA focus, unavailable password check, unconfirmed keyboard focus, and missing editable role using reason codes and counts only; it still never records input text, clip content, titles, or process names. Keep all capture and secure-field guards; confirm real typing and Undo in the owner's apps before claiming compatibility. |
| 40 | **Focusable child of an editor container (2026-10-27):** the owner confirmed Antigravity expands on row 39's build, while WhatsApp reports `focus_not_verified`. Do not remove the focus/focusability guards to make it type anyway; automatic approval review rejected that because it could inject into unintended or sensitive fields. A verified Edit, ARIA textbox/searchbox, or writable TextPattern parent may qualify when it itself is not keyboard-focusable only if the `GetFocusedElement` child explicitly reports both keyboard focus and keyboard focusability. Every node on the bounded ancestry path must still pass enabled and non-password checks. Split the remaining focus failure into missing focused-element status versus a non-focusable editor container so subsequent testing is decisive without storing typed content or app metadata. All existing capture, secure-desktop, process, native-password, exclusion, focus-change and injected-key guards stay in place. WhatsApp compatibility remains unverified until the owner tests this build. |
| 41 | **Read-only focus evidence for WhatsApp (2026-10-27):** the owner's row 40 test reports `focused_element_flag_missing`; the UIA element returned as focused says its `HasKeyboardFocus` flag is false, while no existing MSAA text-role fallback qualifies. Keep abstaining until another independent focus signal can be verified. The local test status may append bounded numeric UIA/MSAA role and state flags, editable-role and writable-pattern booleans, plus HWND/caret equality booleans. It must never retain or display window titles, process names, typed aliases, clip text, or accessibility Name/Value. This diagnostic changes no eligibility or injection rule and stays on the worker thread. |
| 42 | **Focused client plus verified editor ancestry (2026-10-27):** the owner's row 41 WhatsApp diagnostic reports a focusable UIA Pane whose keyboard-focus flag is false, while an HWND-rooted MSAA client reports focused and focusable. The generic client signal alone is insufficient to insert text. For this Pane case only, use MSAA state from the exact focused HWND to permit the existing bounded UIA ancestor walk, and expand only if an ancestor independently exposes a known Edit, ARIA textbox/searchbox, or writable Text+Value role and both the Pane and that editor explicitly report keyboard focusability. Every node still must report enabled and non-password; MSAA protected, read-only, hidden, and unavailable flags veto this fallback. A known editor ancestor that explicitly claims keyboard focus may also qualify. If no verified editor is found, abstain and show only bounded numeric ancestor control types in the local diagnostic; focus failure may additionally name which HWND supplied MSAA state. The process, input-desktop, native password, password-manager, excluded-app, focus-change, injection, and capture guards remain. This is a test build: owner typing and Undo checks are still required before claiming WhatsApp support. |
| 43 | **Bounded child-editor check for WhatsApp (2026-10-27):** the owner's row 42 test matched twice but sent nothing; the focused UIA Pane's only ancestor is a Window (`50033>50032`), so there is no verified ancestor editor. For this already focusable Pane and verified MSAA client focus only, inspect at most 64 raw UIA descendants to a depth of seven levels on the worker thread. Expand only if the complete scan finds exactly one descendant explicitly reporting keyboard focus and a focusable Edit, ARIA textbox/searchbox, or writable Text+Value role, with enabled and non-password checks on it and every ancestor. Multiple focus claims, an incomplete scan, or no verified editor abstains. Diagnostics include only bounded counts and control types; no Name, Value, text, process title, or typed shortcut is read. The hook, capture, secure-desktop, process, exclusion, native password, focus-change and injected-key guards remain. This is a local compatibility attempt, not evidence of WhatsApp support until the owner tests typing and Undo. |
| 44 | **Folder editing, separate pin and favorite behavior, and group dragging (2026-10-29):** the Dashboard exposes local folder rename using the existing stable folder ID; nested paths and clip labels refresh from the store. Pin keeps a clip at the top of both the dock and Dashboard even under alternate sorts; favorite changes only the Favorites filter and badge. Type filter counts derive from the current folder, section, search, and source within the loaded 200-clip library window. The dock and Dashboard allow Ctrl/Shift or checkbox selection, group folder moves, and a Windows native drag of up to 20 selected clips. The native data object offers each selected image as a separate PNG file and joins selected non-image text in visual order with blank lines; destination apps decide which offered formats they accept. The Quick dock shortcut recorder captures a validated chord at window level, and Settings gives Quick dock and Inline shortcuts distinct icons. Group external drag and WhatsApp's row 43 inline editor probe still require hands-on target-app testing; no guard, data-plane route, or cloud op format is changed. |
| 45 | **Compact selection correction, pet recovery, and inaccessible editors (2026-10-29):** owner testing showed row 44’s extra selection toolbar pushed the native dock cards out of its fixed five-row layout and checkbox buttons crowded card type labels. Keep card geometry intact: remove those controls, allow Ctrl/Shift selection or a Select mode, and put count, move, and Done actions into the existing dock footer and Dashboard heading. Align sidebar folder counts by reserving the same right-side action space on every row; rename/add controls appear only on hover or keyboard focus. Stage grouped PNGs in one private temporary directory with unique filenames and a single cleanup scan, retaining the 20-clip external drag bound and the existing no-drop cancellation rule. Persist a pixel pal show/hide toggle reachable from the tray and Dashboard after the pal disappears. Owner diagnostics still show no verified writable text role in the first tested editor and no confirmed keyboard focus in YouTube; do not infer an editable field from a generic Pane or Document, including a read-only accessibility state. Keep the approved password, focus, process, desktop, and capture guards; physical app compatibility remains unverified. |
| 46 | **Dashboard-only bulk actions and pal context menu (2026-10-30):** owner rejected multi-select and group drag in the Quick dock after hands-on testing. Remove the dock selection controls and group drag payload, leaving single-clip copy, drag and folder drop intact. Keep Dashboard selection solely for local bulk move, add-label and confirmed delete; partial failures remain selected for retry. The pal opens a native right-click menu with Settings and Hide Pal; hiding persists through the existing settings store, and tray/Dashboard controls restore it. The desktop inline hook still requires a verified writable, enabled, non-password editor and confirmed focus. Generic browser panes and read-only documents do not qualify, so universal website expansion cannot be asserted from this hook; no capture or secure-field guard is weakened. |
| 47 | **Dashboard bulk organization without group drag (2026-10-30):** the owner confirmed multi-selection belongs only in the Dashboard. While Select clips is active, disable all card drag and single-clip action controls; keep the dock entirely single-clip. The existing Dashboard heading contains a folder move and compact Actions menu for one shared label, a confirmed batch delete, adding/removing favorites, pinning/unpinning, and creating one ordered inline shortcut from at most five selected clips. Reuse the local clip mutation and inline shortcut APIs; keep failed batch items selected for retry. The shortcut dialog still lets the owner reorder clips before save. No change to the server data plane, signed op format, capture guards, or cross-app inline safety. |
| 48 | **First Windows beta updater and temporary local-only release (2026-11-01):** an installed agent checks a build-time-selected public GitHub beta release feed in the background, downloads a newer per-user Inno installer into private local app data, and verifies an Ed25519-signed manifest, exact version, size, and SHA-256 before staging and again before launch. The signing private key stays outside the repository and installer. A normal tray Quit launches the verified installer after the agent has closed its windows and SQLite; the silent installer starts the new agent. The first updater-enabled version must be installed manually because older copies have no updater. While public Google consent is pending, a release build may be local-only: it hides account and sync actions and does not construct a cloud account client. The update check never runs on the hotkey or capture path, never carries clipboard data, and cannot disable local use when offline. This gives existing testers a path to later account-enabled builds without putting mutable remote UI code into the desktop webview. The beta feed is `AkshitBhandariCodes/DownloadSnipWise`; the unsigned installer and exact upgrade flow still require a clean Windows machine test before distribution. Windows code signing remains a public-release gate. See `docs/AUTO-UPDATE.md`. |
| 49 | **Push-to-main Windows beta distribution and explicit install option (2026-11-03):** preserve row 48's signed-manifest updater and public release feed. A Windows CI job runs full tests and lint and builds a numerically increasing local-only beta. Once the six source-repository release secrets are configured and the owner enables publication after a clean install and upgrade test, CI uses SSL.com eSigner cloud signing to Authenticode sign the app and installer, signs and verifies the final installer hash, smoke-tests a clean per-user install, and publishes a prerelease with all four update assets to the separate public download repository. This assumes the individual publisher can obtain and enroll an IV certificate; the signing round trip remains untested until then. Until the gate is enabled, CI produces only an unsigned review artifact; partial configuration fails. This maintains the code-signing gate and keeps the private source and update signing key out of the download repository. The Dashboard exposes the staged version with Install now and Later; install requests use the authenticated local IPC bridge, verify the staged file, and invoke the existing clean-shutdown path before running it. The first 0.2.1 build still requires manual installation and uses tray Quit for its first update. The worker never enters the clipboard/hotkey path; Mac releases and account onboarding remain separate work. See `docs/AUTO-UPDATE.md`. |

| 50 | **Windows activity island (2026-11-03, owner-requested):** add a small content-free native pill at the primary monitor work-area top center. It never activates while idle, reacts after guarded captures with a short Saved state, and opens the existing resident Quick dock immediately below it on click, retaining search, filters, conversion, and the guarded paste path. The tray can show or hide it for the current session. Its dedicated Windows message thread owns rendering and positioning; shutdown closes it, protected desktops suppress it, and full-screen windows suppress it. This adds a desktop entry point alongside the pal without changing clipboard guards or introducing a network step on capture/hotkey paths. Windows compile and automated checks do not establish visual/DPI/focus correctness; physical Windows testing remains required. Linux and Android clients and Drive compatibility are future work, not included in this Windows overlay. |

| 51 | **Explicit offline nearby copies (2026-11-03, owner-requested):** the Windows Dashboard can receive for two minutes or send one selected saved clip directly over a private IPv4 LAN. Versioned protobuf multicast discovery has a manual-address fallback; all sockets stay behind a platform interface. Fresh X25519/Ed25519 session keys, HKDF-separated directional XChaCha20-Poly1305 records, signed ciphertext and sequence checks protect each transfer. Both screens must display the same verification code and both people must confirm before clip content is sent. The receiver saves a fresh local copy, with no automatic clipboard write, Drive upload, folder assignment, or account enrollment. A sender can stop an in-flight session but cannot recall an accepted saved copy, as documented in the UI and the row 16 exception. Capture guards and the control-plane boundary remain intact. This is an experimental one-time sharing beta, not automatic history convergence or an audited security guarantee; two real Windows machines must still validate discovery, firewall, consent, and disconnect behavior. See `docs/NEARBY-SHARING.md`. |

| 52 | **Dedicated morphing Windows notch tray (2026-11-03, owner correction with video):** supersede row 50's floating pill that opens the ordinary Quick dock. A third independent local WebView is attached to the primary work-area top edge. The same native window transitions from a five-DIP handle to a small hover reveal and expands downward into a black rectangular clipboard tray on click, with concave top shoulders and rounded lower corners. The tray has its own search, type/folder/pin filters, horizontal cards, copy/pin controls, and an expandable local clip preview. Double-click/Enter uses the existing guarded paste path. Escape, the collapse control, or focus loss retracts it; idle/hover states do not activate. Motion honors the system reduced-motion preference. Its lifecycle, geometry and focus stay behind the Windows platform boundary, and expanded visibility is tracked independently for capture feedback. The hotkey Quick dock retains its own window and layout. Browser interaction and geometry checks do not substitute for a physical Windows hover/focus/DPI check. See `docs/ISLAND-TRAY.md`. |

| 53 | **First-release scope and full-feature island (2026-11-03, owner-requested):** ship the 0.3.0 draft with local capture/history, Dashboard, Quick dock, pixel pal, conversion, organization, native drag-out, and the animated island. The island now hosts the same App/dock components and theme tokens as the original tray rather than a second reduced feature set; conversion/dialog expansion and native drag ownership route to its own WebView. Exclude account/Drive UI and disable the experimental Nearby service in release builds. New installations enable inline shortcuts with all existing editor/capture guards; explicit off settings stay off. The owner explicitly approved unsigned Windows beta installers to release the draft without a paid certificate, superseding the earlier public Authenticode gate for this draft. Ed25519 manifest verification remains mandatory. Push-to-main CI uses two publication secrets, optional complete eSigner credentials, and an owner-enabled release variable after testing. CI versions advance from 0.3.0. Updated clients check every 30 minutes and open a direct Install update/Later dialog for each newly staged version. Source edits/builds do not themselves enable GitHub publication. See `docs/AUTO-UPDATE.md`. |

| 54 | **One Windows clipboard tray and exclusive feedback (2026-11-03, owner correction):** retire the standalone Quick dock WebView. The island is the only clipboard window for the global shortcut, Pal double-click, tray icon/menu and legacy shelf IPC; Dashboard stays independent. Automatic shortcut selection prefers Ctrl+Shift+V, preserving custom bindings. Hiding the island does not end the agent or its hotkey thread, and opening through an entry point restores it. Copy feedback uses only visible Pal speech or one notice centered in the active monitor work area, even if Dashboard is open; capture refreshes do not also bounce Pal or reveal a Saved island. Deduplicate listener/recovery delivery of one clipboard change without suppressing deliberate repeated Copy or hashing sensitive data. Inline expansion reuses an MTA UIA client, verifies a fresh focused element for every attempt, limits connection/transaction waits to 200 ms, and rejects verification taking over 500 ms instead of injecting late. Password, process exclusion, secure-desktop, editable-field and input-generation guards remain mandatory; slow or unsupported editors may still be skipped safely. A 0.3.1 installer is prepared for physical hotkey, Pal, notification-latency and first-attempt editor testing. |

| 55 | **Visible compact favorites, static drag cue and persistent update actions (2026-11-03, owner-requested):** compact island cards expose the existing favorite toggle beside Pin. Render the green copy-plus cue as static, pointer-transparent card HTML; the native drag window retains its OLE press ownership and alpha-1 hit testing but draws no second visible plus, and unchanged hover placements do not repaint or reset an active press. Native preview bounds exclude overlapping card actions. Verified staged updates expose persistent Install update actions in Dashboard and island, including after Later defers the Dashboard modal. Both surfaces refresh local staged status on mount/events; the worker also emits update availability to the island. Signed-manifest verification, clean install/relaunch, local history preservation and offline clipboard behavior remain unchanged. CI patch numbers add two to the workflow run number so even the first published build upgrades manual candidate 0.3.2. This is packaged as local test candidate 0.3.2; it does not itself enable CI publication or publish a release. |

### 14.2 Deferred — open questions

| # | Question | Blocked on |
|---|---|---|
| 1 | Web console page designs | After desktop design system settles |
| 2 | Whether converters ever move to Go | Only if UI latency becomes a measured problem |
| 3 | Which AI provider(s) for the action layer, and BYO-key UX | Phase 6 |

### 14.3 Rejected — with reasons, so nobody re-litigates

| Option | Why not |
|---|---|
| Tauri + Rust backend | Pivot to Go. One codebase for agent + services. |
| Electron / Tauri as the agent shell | Adds a 2nd process and an IPC hop on the hotkey path; reintroduces non-Go |
| Wails v2 | macOS `NSApp` main-thread conflict with any systray library |
| Next.js as the desktop app | A web page cannot watch a clipboard; SSR is useless in a webview |
| AWS S3 | $0.09/GB egress — 10× the bill for identical data |
| OneDrive / MS Graph | Azure AD app registration + Microsoft consent review |
| iCloud Drive | No public third-party API exists |
| Dropbox | 2 GB free is far too small for image-heavy history |
| GORM / ent | `sqlc` + `pgx` + Atlas is the 2026 default; compile-time types, no reflection |
| Folder count as the enforced meter | The server cannot see folders under E2EE — unverifiable, and a poor value proxy |
| Proxying user data through our servers | Would destroy the $0 free-tier economics that are the core moat |

### 14.4 For AI agents

Before changing anything in this repo:

1. **Read the rationale, not just the decision.** Every row in §14.1 exists because the
   obvious alternative was considered and rejected for a stated reason.
2. **Never add a data path through the server.** If a feature seems to need it, the feature
   is wrong, not §4.2.
3. **Never weaken or bypass a guard in §4.4.** The `Sensitive` guard is a correctness and
   trust requirement, not a filter you can toggle.
4. **`pkg/` is shared.** Logic that needs to exist in both the agent and a service belongs
   there, not duplicated.
5. **Add OS calls to `platform/`, not inline.** The interface boundary is what makes the
   immature tray dependency survivable.
6. **Do not add an ORM.** `sqlc` + `pgx` + Atlas.
7. **The current UI is intentionally deleted.** Do not restore it, and do not treat its
   markup as a design reference. Behaviour specs in §13.1 are the only thing worth
   salvaging.
8. **If you are tempted to add a data field, ask what the server can see about it.** Under
   E2EE it sees only sizes, counts, types, and timestamps.
