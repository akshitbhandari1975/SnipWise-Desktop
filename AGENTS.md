# AGENTS.md

**Read `PROJECT.md` before you touch anything.** It is the source of truth for what we
are building, what we are deliberately not building, and the rationale behind every
load-bearing decision. If you are about to change an architectural decision, you must
first have read its row in §14 and its stated reason.

## Commands

```bash
task dev        # run API + worker + Postgres + Redis + MinIO
task build      # build all Go modules
task test       # go test ./... across the workspace, then bun test
task lint       # golangci-lint + tsc --noEmit
task migrate    # apply Atlas migrations to the local Postgres
task --list     # everything else
```

Some tools are not vendored. If one is missing, run the matching `task <tool>:install`.

## Non-negotiables

These are decisions, not preferences. Do not revisit without explicit discussion.

1. **Go for the agent *and* the services**, sharing one `pkg/`. The op format and domain
   model must not be able to drift.
2. **The server is a control plane, not a data plane.** Clipboard ops and blobs move
   device → object store → device. The server is only ever asked "is this user allowed to
   do this?"
3. **Never add a data path through the server.** If a feature seems to need it, the feature
   is wrong — not the architecture.
4. **E2EE is mandatory** (XChaCha20-Poly1305), and ops are signed (Ed25519). The server is
   an untrusted relay: it may drop or replay ops, never forge one.
5. **Never weaken or bypass a capture guard** in `PROJECT.md` §4.4. The `Sensitive` guard
   (password managers) is a correctness and trust requirement, not a toggle.
6. **The agent runs in the user's login session. Never a Windows Service** — Session 0
   has a clipboard the user never sees.
7. **Works fully offline.** No network call on the hotkey path, ever.
8. **The current UI is intentionally deleted.** Do not restore it and do not treat its
   markup as a design reference. The old component behaviour specs in `PROJECT.md` §13.1
   are the only thing worth salvaging.

## Conventions

- **OS calls go behind interfaces in `agent/internal/platform/`.** Never inline a
  platform call — the boundary is what makes the immature tray dependency survivable.
- **Anything needed by both the agent and a service belongs in `pkg/`.** Not duplicated.
- **No ORM.** `sqlc` + `pgx` + Atlas. Compile-time types, no reflection.
- **Free-tier storage cost must stay $0.** It lives in the user's own Drive. Do not
  introduce a server-side data path that would make us pay for user bytes.
- **Hard meters are devices and retention**, because those are the only things the server
  can bill on without decrypting anything. Folder count and byte caps on BYO storage are
  client-side only, and must never be presented as server-enforced.
- **Converters stay in TypeScript** (`packages/converters/`) unless a measured latency
  problem justifies a Go port. That is not currently planned.
- **The agent UI is React, not Next.js.** SSR and network dependence are dead weight in
  an embedded webview. Next.js is the cloud console only.
- **Contracts are protobuf** (Buf). Do not hand-maintain `shared-types`.

## Before you commit

- `task test` and `task lint` pass.
- You have not weakened a guard, bypassed `platform/`, or routed data through the server.
- If you changed an architecture decision, `PROJECT.md` §14 has been updated in the same
  change — the log is only useful if it stays true.
