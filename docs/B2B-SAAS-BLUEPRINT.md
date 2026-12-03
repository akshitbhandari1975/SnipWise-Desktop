# Snipwise: storage, identity, organization, and B2B blueprint

**Status:** Recommendation, 2026-10-18. `PROJECT.md` and its §14 decision log remain
authoritative. This document proposes delivery details; it does not approve a
change to the desktop → encrypted personal sync → paid convenience → teams order.

## Product promise

Snipwise captures privately on the device. A person can find and reuse a clip
without an account or internet connection. Sync is an explicit opt-in for that
person's devices. Team access is a separate, explicit **Publish a copy** action
to a named vault. A personal clipboard or folder is never shared by default.

| Space | Who can read it | Where ciphertext lives | Account needed |
|---|---|---|---|
| This device | Local OS user | Local SQLite/assets | No |
| Personal sync | Paired devices holding the user's key | User's local folder/NAS or Drive first; WebDAV, own S3, or managed R2 later | Drive provider login for Drive; Snipwise login for account/device features |
| Shared vault (later) | Explicitly enrolled vault members and their devices | Separate organization storage namespace, never personal Drive `appDataFolder` | Snipwise organization membership |

Google Drive's `appDataFolder` is hidden per user and app and cannot serve as a
shared team folder. Keep its permission to `drive.appdata`. Drive addresses
files by ID, so the adapter needs a tested manifest, ID cache, and recovery
listing before claiming the head-pointer protocol avoids listing entirely.
[Google app data](https://developers.google.com/workspace/drive/api/guides/appdata),
[Drive file search](https://developers.google.com/workspace/drive/api/guides/search-files).

## Storage and sync choices to show users

1. **This device only (default):** complete capture, search, folders, copy, and
   conversion offline. Offer local encrypted export/backup and a restore drill.
2. **Local folder/NAS:** first sync transport and development harness. State
   clearly that multi-device sync requires each device to access that folder.
3. **Google Drive:** first cloud BYO option for personal sync. Open the system
   browser for provider consent; store tokens in the OS keychain. Show last
   successful sync, waiting changes, storage errors, and how to disconnect.
4. **WebDAV / own S3:** later BYO adapters using the same encrypted op format.
5. **Managed R2:** paid convenience. The API authorizes specific object actions
   and issues short-lived scoped access; devices transfer encrypted bytes
   directly to storage. R2 presigned URLs can grant a single operation on one
   object without handing the desktop the bucket credential.
   [R2 presigned URLs](https://developers.cloudflare.com/r2/api/s3/presigned-urls/).

Use one `BlobStore` interface and the signed, encrypted, append-only op format
already specified in `PROJECT.md` §5. Encrypt payloads and assets on the device
before upload. Sync only after local commit; queue while offline. A device that
was offline for 30 days must converge, including image assets, folder changes,
deletes, and conflicts. Revoke a device's future access and rotate keys where
needed; revocation cannot erase plaintext already downloaded to that device.

**Honest meter:** BYO bytes and folder count are client-side guidance. The
control plane can enforce device and retention entitlements. Managed storage
usage can be metered by the provider. Do not claim $0 total cost: identity,
support, billing, and operations remain.

## Folders and access

Finish local folder behavior before syncing it: create, rename, move, delete,
parent/child navigation, and clear handling of clips in a deleted folder.
Labels remain cross-folder tags. Use stable folder IDs rather than names as
references. Search and filters operate locally over decrypted SQLite data.

Before enabling folder sync, define signed **folder entity ops** in shared
`pkg/`: create, rename, move, and tombstone, with deterministic conflict
handling and migration tests. The current snip op mask and local folder CRUD
do not yet define that protocol. Review the delete policy: a reasonable
default is to move a deleted folder's clips to Unfiled in one local transaction
and emit the corresponding signed moves. Folder trees need cycle detection.

In a future organization, show **Personal** and **Shared vaults** as distinct
roots. A member first selects a clip or folder, the recipient vault, and the
scope, then confirms publication. Publish creates a vault-owned encrypted
copy; the personal original remains private. Vault folders and labels belong
to that vault. Do not treat a folder move as publication.

## Identity and login

Keep local use account-free. Give people a Snipwise account when they need
device management, managed storage, billing, or organization membership.
Google consent authenticates access to Drive and is separate from Snipwise
account identity. Losing a Snipwise login must not silently destroy local data;
resetting account access must not pretend to recover a lost E2EE seed.

Build auth in the Go API with Postgres and the project's `sqlc`/`pgx`/Atlas
conventions. Suggested initial surfaces: account registration and verification,
passkey enrollment/sign-in with an account recovery method, session list and
revoke, device registration and revoke, and a pairing flow that requires both
account authorization and user-controlled E2EE key transfer/recovery. Make
passkeys the preferred sign-in method; NIST recognizes cryptographic
authenticators bound to the verifier as phishing resistant. Keep rotating,
hashed refresh tokens and short access tokens as specified in `PROJECT.md`.
[NIST SP 800-63B](https://pages.nist.gov/800-63-4/sp800-63b.html).

Desktop sign-in should use the system browser and authorization code with
PKCE, then return to the app through a verified redirect. Native public OAuth
clients must use PKCE. Store device refresh tokens and Drive tokens in the OS
keychain, never in the webview or URL logs.
[RFC 8252](https://datatracker.ietf.org/doc/rfc8252/).

Organization SSO comes with the team phase. Support external OIDC identity
providers while Snipwise still owns local sessions, membership, device
registration, and authorization. OIDC is an authentication layer over OAuth;
it does not distribute vault decryption keys.
[OpenID Connect Core](https://openid.net/specs/openid-connect-core-1_0-18.html).

## Team permission and encryption design (design-partner phase)

| Role | Manage members/policy | Publish/edit vault items | Read vault items |
|---|---:|---:|---:|
| Owner/admin | Yes | Yes | Yes |
| Editor | No | Yes | Yes |
| Viewer | No | No | Yes |

Authorization is checked before granting object-store access. Each vault has
its own encryption key, separate from every personal library. Design and
security-review per-device key envelopes, member invite, device addition,
removal, key rotation, and export before writing sharing code. Ed25519 op
signatures authenticate authorship but do not solve key exchange. The server
stores identity, membership, entitlements, public keys, object references,
and audit events; it never stores plaintext or handles a clip's bytes.

Audit only events the system can actually attest: sign-in, device enrollment,
membership/policy changes, scoped storage grants, publish, and revoke. A
server cannot truthfully attest that a member read or copied locally decrypted
content while offline. Be explicit about this limit in any enterprise claim.
Retention policy must specify behavior for offline devices and immutable
backups; "delete everywhere immediately" is not a promise this architecture
can make.

## Delivery gates

| Gate | Build | Proof before moving on |
|---|---|---|
| Desktop habit | Native drag-out, guarded capture, folder completion, macOS parity | Real-app drag/copy matrix, offline capture, no sensitive leakage, measured hotkey latency |
| Personal sync | `localfs` → E2EE ops/assets → recovery → Drive | Two devices converge after 30 days offline; corrupt-head and key-loss drills |
| Account and paid convenience | Own auth, device registry, console, scoped R2, billing | Sign up → pair → sync → revoke; no plaintext or data proxy; measured unit cost |
| Teams | One design partner, explicit vault publication, role checks, key rotation, audit | Unauthorized device cannot decrypt new vault data; revocation and retention limits documented |

Do not sell against the initial price guesses in `PROJECT.md` until willingness
to pay and full per-customer cost are measured. Avoid a lifetime managed
storage promise until the long-run storage liability is modeled. Track only
privacy-safe product measures: weekly successful reuse, sync setup completion,
pairing/recovery failures, paid conversion, storage cost per active customer,
and team publication and retention. Never send clipboard content to analytics.

## Immediate implementation slice after the drag repair

1. Finish local folder rename/delete and parent navigation with UI and store
   transaction tests. Preserve the Sensitive guard and offline behavior.
2. Write the folder-op protocol in `pkg/` and a `localfs` two-device harness.
3. Design recovery and pairing screens, then build the Drive adapter and
   verify ID discovery/recovery against real Drive accounts.
4. Add Snipwise login, sessions, devices, and the minimal console after
   encrypted personal sync works. Add organization tables and SSO with a
   team design partner.
