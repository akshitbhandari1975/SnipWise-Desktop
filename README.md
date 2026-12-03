# Snipwise

A **local-first clipboard manager** for Windows and macOS. It captures what you
copy, classifies it, stores it on your machine, and gives you a `Win+V`-quality
way to search, organise and **convert** it — fully offline, with end-to-end
encrypted sync into storage you own.

- **[`PROJECT.md`](PROJECT.md)** — the vision, the architecture, and the
  decisions behind them. Read this first.
- **[`AGENTS.md`](AGENTS.md)** — the rules for anyone (human or AI) changing
  this repository.
- **[`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md)** — a map into `PROJECT.md`.

## What is built

Phase 0 is complete. Phase 1 has a portable Windows test bundle with local
capture, a dock, and a library connected to SQLite. It is not a signed release.

| Piece | State |
|---|---|
| `pkg/op` | **Real.** Op format, deterministic canonical encoding, Ed25519 signing, per-field LWW merge, Lamport clocks, drop detection. 56 tests. |
| `pkg/snipmodel` | **Real.** Domain types shared by the agent and the services. |
| `agent/` | Session clipboard watcher for text, guarded 150 ms capture, local SQLite WAL + FTS5, folders, labels, restore, Windows tray, hotkey fallback, WebView2, and authenticated local IPC. Image assets remain Phase 1 work. |
| `apps/agent-ui` | React quick shelf and library. Browser development mode uses sample clips; the packaged native app reads the local agent. |
| `services/api` | Skeleton. `/healthz`, `/readyz`, `/version`. No product endpoints (phase 4). |
| `services/worker` | Skeleton. Job supervisor, no jobs registered yet. |
| `services/sync-gw` | Phase 3 placeholder. |
| `packages/converters` | 31 converters, carried over from the previous implementation. 16 tests. |
| `infra/` | Postgres 16 + Redis + MinIO compose, Dockerfiles, Atlas schema and initial migration. |

See [the local-first implementation notes](docs/LOCAL-FIRST.md) for the exact
capture boundary, supported formats, and remaining Phase 1 gates.

## Requirements

| Tool | Version | Why |
|---|---|---|
| [Go](https://go.dev/dl/) | 1.25+ | The agent and the services |
| [Bun](https://bun.sh) | 1.4+ | TypeScript, tests, dependency management |
| [Task](https://taskfile.dev) | 3.x | The task runner (`task --list`) |
| [Docker](https://docs.docker.com/get-docker/) | any recent | The local service stack |
| [golangci-lint](https://golangci-lint.run) | latest | `task lint:go` |
| [Atlas](https://atlasgo.sh) | latest | `task migrate` |

## Quick start

```bash
# TypeScript dependencies
bun install

# Local service stack: postgres, redis, minio
task up

# Run the api and worker
task dev
```

## Commands

```bash
task test       # go test across all modules + bun test
task lint       # golangci-lint + TypeScript typecheck
task build      # build every Go module
task migrate    # apply Atlas migrations
task fmt        # gofmt the tree
task bundle:windows  # portable Windows test ZIP
task --list     # everything else
```

To test the Windows desktop build, run `task bundle:windows` and extract
`dist/SnipWise-Windows-Test.zip`. Keep `SnipWise.exe` next to `www/`, then
launch it in your **desktop login session**. See
[the test instructions](docs/WINDOWS-TEST-BUILD.md). Do not run it as a
Windows Service.

Go modules are listed explicitly in `Taskfile.yml` because the repository root is
not itself a Go module. Adding a module means adding it there too.

## Layout

```
agent/          desktop process (Go) — tray, hotkey, capture, sync, E2EE
services/       control plane (Go) — api, worker, sync-gw
pkg/            shared by agent and services — op format, domain model
proto/          protobuf contracts for the service API and local UI bridge
packages/       TypeScript — converters, design system, generated client
apps/agent-ui/   React webview UI — quick shelf and library
infra/          compose, Dockerfiles, Atlas schema
docs/           architecture map
```

## Two things to understand before reading any code

**The server is a control plane, not a data plane.** Ops and blobs move device →
object store → device. The server only answers "is this user allowed to do
this?" That is what makes the free tier cost us nothing, and it is not
negotiable. See `PROJECT.md` §4.2.

**Sync ops are signed, and signing is byte-exact.** `pkg/op` uses a
hand-rolled fixed-order binary encoding rather than protobuf or JSON, because
Ed25519 covers exact bytes and Go randomises map iteration order. Read the header
comment in `pkg/op/canonical.go` before changing anything in that package.

## License

MIT
