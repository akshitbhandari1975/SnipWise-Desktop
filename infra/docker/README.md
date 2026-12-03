# SnipWise cloud development stack

This Compose file runs the future **control plane** locally. The desktop agent
runs in the user's login session, stores snips in local SQLite, and does not need
these containers to capture or search clipboard history.

```bash
docker compose -f infra/docker/docker-compose.yml up -d
docker compose -f infra/docker/docker-compose.yml down
```

| Service | Local port | Purpose |
|---|---:|---|
| API | 8080 | Account, entitlement, and device control plane |
| Worker | — | Background control-plane jobs |
| Postgres 16 | 5432 | Control-plane metadata |
| Redis 7 | 6379 | Rebuildable cache and queue |
| MinIO | 9000, 9001 | Local S3-compatible adapter testing |

Clipboard ops and blobs must never pass through the API or worker. See
[`PROJECT.md` §4.2](../../PROJECT.md#42-the-decision-everything-follows-from).
