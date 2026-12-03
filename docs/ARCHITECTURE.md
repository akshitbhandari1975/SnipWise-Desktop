# Architecture

**The architecture is documented in [`PROJECT.md`](../PROJECT.md).** This file
is only a map to the parts of it you probably want.

> The version of this document that described the old Tauri/Rust desktop app has
> been removed. That system no longer exists in the tree — its source is
> preserved on the `legacy/ui` branch if you need to consult it.

## Start here

| If you want to know… | Read |
|---|---|
| What we are building and why | [`PROJECT.md` §1 — The Vision](../PROJECT.md#1-the-vision) |
| What we are deliberately **not** building | [`PROJECT.md` §1.5 — Anti-goals](../PROJECT.md#15-explicit-anti-goals) |
| How the pieces fit together | [`PROJECT.md` §4 — Architecture](../PROJECT.md#4-architecture) |
| Why the server is not a data plane | [`PROJECT.md` §4.2](../PROJECT.md#42-the-decision-everything-follows-from) |
| How sync works | [`PROJECT.md` §5 — Sync Protocol](../PROJECT.md#5-sync-protocol) |
| The exact op wire format | [`pkg/op/canonical.go`](../../pkg/op/canonical.go) header comment |
| Server database schema | [`infra/atlas/schema.sql`](../infra/atlas/schema.sql) |
| Local capture and SQLite | [`docs/LOCAL-FIRST.md`](LOCAL-FIRST.md) |
| Current phase and roadmap | [`PROJECT.md` §12 — Roadmap](../PROJECT.md#12-roadmap) |
| Which decisions are open | [`PROJECT.md` §14.2 — Deferred](../PROJECT.md#142-deferred--open-questions) |

## The three shapes in the tree

**`pkg/`** — shared by the agent *and* the services, so the domain model and the
op format cannot drift between them. This is the strongest structural argument
for Go, and it is why `pkg/op` is the first thing built.

**`agent/`** — the desktop process. Tray, global hotkey, clipboard watcher, local
SQLite, sync engine, E2EE, and the host for the embedded webview. Every OS call
sits behind an interface in `internal/platform/`; the reason is in that package's
doc comment.

**`services/`** — the control plane, containerised. `api` and `worker` are real
skeletons with a health surface; `sync-gw` is a phase 3 placeholder. None of them
can accept, store, or log clipboard content.

## Reading order for a new contributor

1. This file.
2. `PROJECT.md` §1 and §14. Skim, do not memorise.
3. `pkg/op/canonical.go` — the header comment is the wire format, and the tests
   next to it explain why it is built the way it is.
4. `AGENTS.md` — the rules you are expected to follow.

## Where the full spec lives

`PROJECT.md` is the single source of truth. It is written to be read by humans
and by AI agents alike, and §14 is a decisions log: read the stated reason
before changing anything in it.
