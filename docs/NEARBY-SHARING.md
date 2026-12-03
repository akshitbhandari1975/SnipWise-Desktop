# Nearby sharing beta

**Deferred from the 0.3.0 first public draft by owner request.** Release builds
disable the service, and the release UI has no Nearby entry point. The notes
below describe the earlier experimental 0.2.4 candidate.

This is a one-time copy of a selected saved clip between two running SnipWise
agents on the same private IPv4 LAN. It works without Internet, an account, or
Drive. It does not merge histories or enable continuous clipboard sync.

## Try it on two Windows computers

1. Install the same nearby-enabled build on both computers. Connect both to
   the same Wi-Fi or Ethernet network. A local hotspot can also provide that
   network; Internet access is unnecessary.
2. Open the Dashboard on the receiver, choose **Nearby → Receive nearby**,
   and leave that dialog open. Receiving is available for two minutes.
3. On the sender, use a clip's **More → Share nearby** action, or open
   **Nearby → Send a clip** and select a saved clip.
4. Choose **Find receiving devices** and select the receiver. If discovery is
   blocked, enter the exact IPv4 address and port shown on the receiver.
5. Compare all eight digits on the two screens. Both people must choose
   **Codes match**. Decline if they differ. The receiver then saves a new
   local copy; nothing is pasted or added to Drive automatically.

Closing the dialog or choosing **Stop sharing** closes its LAN listener,
connection, and discovery session. Expiry and app shutdown also close them.
A local copy already committed by an accepted transfer cannot be recalled.
An interrupted acknowledgment can leave a saved copy even when the sender
reports a failure; check the receiver's history before retrying.

The first build accepts one text, code, link, color, or PNG image clip at a
time, up to 10 MiB. It does not send folders, history, files, or executable
content. Received images are decoded within dimension/pixel limits and
re-encoded before storage. Received copies use fresh local IDs and carry no
sender pin, favorite, folder, alias, or account identity.

## Networking

Network operations are isolated behind `agent/internal/platform/nearby`.
The receiver binds an ephemeral TCP port to a private IPv4 interface. If
several interfaces are up, it prefers a physical interface over common
virtual adapters. Turn off an interfering VPN or virtual adapter if the
shown address is not reachable by the other computer.

Discovery uses versioned protobuf query/reply datagrams on multicast group
`239.255.83.87:48197`, with local-link TTL 1. It advertises only a generic
receiver name and transfer port. This is SnipWise discovery, not Apple
AirDrop, Windows Nearby Sharing, or mDNS compatibility. Discovery is untrusted;
matching verification codes authenticate the session instead of device names.

Windows Firewall may ask to allow SnipWise on a private network. SnipWise
makes no firewall changes itself. Guest Wi-Fi client isolation, VPNs, or
blocked multicast can prevent discovery; the manual address bypasses discovery
but cannot bypass blocked TCP connectivity. Public-address, hostname,
loopback, and IPv6 transfer targets are rejected in this first LAN adapter.

## Protocol and consent

All LAN and local control contracts are generated from
`proto/snipwise/nearby/v1/nearby.proto`. This protocol is separate from personal
Drive sync ops: it creates a local copy and does not enroll devices in a
vault or grant access to historical clipboard contents.

Each connection creates fresh X25519 and Ed25519 keys and a 32-byte random
challenge. The versioned hello signs its public keys and challenge. A
canonical sender-then-receiver transcript and the shared secret feed HKDF-SHA256,
with separate labels for each direction and the eight-digit verification
code. Ed25519 keys identify this session only, not a verified person or
account. Both users must compare and approve the same code to authenticate
their direct connection; clicking without comparing defeats that protection.

Records use XChaCha20-Poly1305 with fresh random 24-byte nonces. The transcript,
direction, and monotonic sequence number are authenticated. An Ed25519
signature also covers that associated data, nonce, and ciphertext. The
receiver rejects a changed signature, altered ciphertext, incorrect nonce
length, replayed or reordered record, and wrong-direction record. Framing and
image/payload limits bound allocation. A two-minute session deadline bounds
unconfirmed connections. Only one connection can be pending per agent.

Only encrypted type/size metadata is exchanged before confirmation; clip
title/content/bytes are transmitted after both approvals. The received copy
is saved through the existing local store with no clipboard write or cloud
outbox. Existing capture and sensitive-field guards continue to determine
which original clips can be stored; nearby sharing reads only an explicitly
selected saved clip. No clip contents or verification codes are logged.

This is a new experimental protocol, not an independently audited security
claim. Real-device firewall, multicast, DPI/UI, disconnect, and physical
confirmation tests remain release gates. Automated tests cover two local
agents, text and image saving, consent from both users, decline, stale
confirmation, cancellation, unauthenticated API access, forged hello,
replay, reflected/wrong-direction records, tampering, and bounded inputs.

Validation on 2026-11-03: the project test suite and lint pass, focused
transfer/API tests pass with the Go race detector, and the opt-in discovery
probe passes on the Windows host using its real LAN adapter. The discovery
probe is a one-host check and does not establish router/firewall behavior
between two physical computers. To repeat it in PowerShell, set
`$env:SNIPWISE_TEST_LAN="1"` and run
`go test ./agent/internal/platform/nearby -run TestLANDiscovery -count=1 -v`.

The local Windows 0.2.4 installer is in `dist/installer/0.2.4/`. It is unsigned
and has not been published as an automatic update. Install that candidate on
both test PCs before trying this flow.

The Go transfer engine and network adapter are portable. This build exposes
the flow in the Windows Dashboard. Linux and Android app surfaces are not
implemented by this feature, and it does not interoperate with a phone's
built-in sharing service.
