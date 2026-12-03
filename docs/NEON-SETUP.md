# Neon development database

SnipWise uses Neon for its **control-plane Postgres database**. Users, devices,
sessions, entitlements, and sync indexes belong here. Encrypted clipboard ops and
blobs stay in the user's own storage and never pass through the API or Neon.

| Resource | Value |
|---|---|
| Neon project | `SnipWise` (`old-bread-17341657`) |
| Organization | `Akshit` |
| Region | AWS Singapore (`aws-ap-southeast-1`) |
| PostgreSQL | 18 (the owner chose to retain the created project) |
| Database / role | `snipwise` / `snipwise` |
| Default branch | `main` (`br-little-paper-az4a3dzm`), reserved for a later production rollout |
| Working branch | `development` (`br-quiet-waterfall-azpj70q2`) |
| Schema | `20260927000000_init.sql` applied to `development` on 2026-10-24 |
| Development compute | Pooling enabled; direct and pooled connections verified |

The local Docker stack uses PostgreSQL 16. Both versions need migration and API
coverage before launch; this setup does not select a production major version.

## Connections and migrations

The Neon plugin can retrieve a branch connection string without granting the
desktop app database access. Select the `development` branch and `snipwise`
database. Keep real URLs in a local secret store or deployment environment, never
in this repository. The Windows-mounted workspace does not provide dependable
Unix file permissions, so avoid saving credentials under the project directory.

- `DATABASE_URL`: **direct** Neon connection for Atlas, with
  `search_path=public` in its query parameters. Atlas's PostgreSQL migrations
  require that explicit schema path here.
- `SNIPWISE_DATABASE_URL`: **pooled** Neon connection for the future Go API
  process. A pooled hostname contains `-pooler`; the direct hostname does not.

The committed migration directory includes `atlas.sum`. After installing the
[Atlas CLI](https://atlasgo.io/getting-started), run `task migrate` with
`DATABASE_URL` set to the direct branch URL. `task migrate:install` uses Atlas's
official installer on Linux/macOS; on native Windows, follow the
[official Windows binary instructions](https://atlasgo.io/faq/atlas-on-windows).
Do not migrate `main` as part of routine development.

`task dev` still starts the local Docker services with local PostgreSQL. The
current Go API exposes health/version endpoints and does not yet use
`SNIPWISE_DATABASE_URL` for accounts or sync. Creating this database does not
make login or cross-device sync functional; those require the planned Go API,
device pairing, Drive authorization, and agent sync wiring.

No Neon Auth, Object Storage, Functions, or Data API resources were enabled.
Authentication remains in SnipWise's Go services, and free-tier encrypted clip
storage remains in each user's Google Drive `appDataFolder`.
