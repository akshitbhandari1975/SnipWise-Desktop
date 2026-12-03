# Atlas configuration for the Snipwise control-plane database.
#
# We use the versioned migration workflow deliberately: sqlc generates typed
# queries from these migrations, so a migration that is edited after release
# silently desynchronises the generated code from the database.
#
# This project does NOT use the declarative workflow, even though a schema.sql
# exists. The declarative workflow derives migrations from the schema and can
# produce destructive diffs; a hand-reviewed migration file is auditable, and
# the schema is the reference it is diffed against.

env {
  src = [
    "file://infra/atlas/schema.sql",
  ]
  dev = [
    "docker://postgres/16/dev?search_path=public",
  ]
  url = "postgres://snipwise:snipwise@localhost:5432/snipwise?search_path=public&sslmode=disable"
  migration {
    dir = "file://infra/atlas/migrations"
    format = atlas
  }
}
