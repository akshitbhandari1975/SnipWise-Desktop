# Snipwise sync protocol

Status: desktop enrollment, a durable local outbox, folder and label ops, and
manual/background sync are implemented for a Windows test build. The local
two-device harness passes; live Google Drive and Windows consent still need
hands-on validation. `PROJECT.md` §4–§8 and §14 remain authoritative.

## Boundary

Captures stay on the device until a user enables a vault. A device encrypts
and signs before sending objects directly to local storage or Google Drive.
The Snipwise API never transports op or image bytes. The hotkey and capture
path have no network dependency. A network failure queues work; it cannot
discard a locally committed capture.

Personal and organization vaults have different random 256-bit keys and
different storage namespaces. Google Drive `appDataFolder` is **personal**;
Google does not permit sharing its contents. A team vault needs its own object
store namespace and API-authorized, short-lived scoped access. Moving a local
clip into a folder is not publication. Publishing to a team vault is an
explicit, user-initiated copy with a named destination and scope.

## Wire format v1

Each enrolled device has a UUID and Ed25519 keypair. A vault has a UUID and a
random 256-bit content key. A trusted roster of device IDs to public keys
comes from pairing or organization authorization; remote objects cannot add
devices to it.

```
vaults/<vault-uuid>/
  heads/<device-uuid>.json
  segments/<device-uuid>/<20-digit-sequence>.bin
  blobs/<sha256-of-plaintext>.bin

orgs/<organization-uuid>/vaults/<vault-uuid>/
  heads/...  segments/...  blobs/...
```

The device is the sole writer of its head and segments. A segment contains
canonical signed `pkg/op` bytes, previous segment SHA-256, and no plaintext
metadata. It is encrypted with XChaCha20-Poly1305 using a fresh random nonce.
Associated data binds vault ID, device ID, and sequence. Blob ciphertext is
encrypted separately; its associated data binds vault ID and content hash.
The reader recomputes the blob hash after decryption.

A head is signed by its device. It contains the vault ID, device ID, sequence,
last segment digest, and Lamport watermark. Upload order is blob → immutable
segment → head. The head is the commit marker. A failed head update can be
retried with the already uploaded segment. Readers reject signature failures,
unknown devices, broken hash chains, rewritten or rolled-back heads, wrong
keys, altered ciphertext, and non-increasing per-device Lamport values.

The local database must commit applied ops and the corresponding remote cursor
in one transaction. Re-reading an op is harmless because `pkg/op` folds by op
ID and per-field `(lamport, device_id)` order. No wall clock decides a merge.

## Storage adapters

- `localfs`: development harness and private folder/NAS transport. It writes
  temporary files and commits them by rename. A shared folder must be
  accessible to every enrolled device.
- `drive`: direct Google Drive `appDataFolder` transport using the official Go
  client and `drive.appdata` scope. File names are encoded flat keys. The
  adapter accepts a file-ID cache and discovers unknown IDs by exact-name
  search. The app must persist `KnownIDs()` in private local storage. Real
  Drive validation must exercise delayed listing, duplicate recovery, rate
  limits, token expiry, and account disconnect before enabling this in UI.
- Team storage: separate managed bucket/prefix. The control plane checks
  membership and role before granting a short-lived object operation. Devices
  still encrypt and transfer bytes directly to the store. The implementation
  rejects using the personal Drive adapter for an organization vault.

## Enrollment and recovery gate

The Windows agent creates a device keypair and derives vault material from a
24-word recovery phrase. It stores private material in Windows Credential
Manager and presents the phrase during account creation. The API verifies a
recovery-key signature before registering another device; the trusted roster
comes from that account, not Drive. Snipwise account login and Google consent
are distinct; losing the recovery phrase can make the encrypted library
unrecoverable. The SQLite outbox and remote cursors persist across restarts,
and applied ops and cursors commit together. Images upload before the op that
references them becomes visible through a head update. The current UI asks the
owner to acknowledge saving the phrase; a stronger restore challenge remains
a release gate.

## Organization gate

The control plane owns organization IDs, membership, roles, device public
keys, storage grants, entitlements, and truthful audit events. Owner/admin can
manage members; editor can publish and edit; viewer can read. It stores no
content keys or plaintext. Each authorized device receives a vault-key
envelope through a security-reviewed invite/pairing flow. Removing a member
blocks future grants and triggers key rotation for new content; it cannot
erase content that an offline device already decrypted. A separate vault
read model prevents shared clips from appearing in a personal library by
accident. Folder IDs and labels are scoped to their vault.

Before release, prove: two real devices converge after a long offline period;
folders, tombstones, images, and conflicting edits converge; corrupt heads
and key loss have clear recovery; a revoked or unknown device cannot read new
team content; Drive and managed storage operate with no Snipwise data proxy.
