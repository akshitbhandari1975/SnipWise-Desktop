-- Generated from infra/atlas/schema.sql by `task migrate:diff`.
--
-- Control-plane metadata only. No table here can hold clipboard content; see
-- the header comment in schema.sql and PROJECT.md §4.2.

-- CreateTable
CREATE TABLE "users" (
    "id" UUID NOT NULL DEFAULT gen_random_uuid(),
    "email" text NOT NULL,
    "password_hash" text NOT NULL,
    "created_at" timestamptz NOT NULL DEFAULT now(),
    "updated_at" timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT "users_pkey" PRIMARY KEY ("id"),
    CONSTRAINT "users_email_unique" UNIQUE ("email")
);

-- CreateTable
CREATE TABLE "devices" (
    "id" UUID NOT NULL DEFAULT gen_random_uuid(),
    "user_id" UUID NOT NULL,
    "name" text NOT NULL,
    "os" text NOT NULL,
    "public_key" bytea NOT NULL,
    "last_seen_at" timestamptz NOT NULL DEFAULT now(),
    "paired_at" timestamptz NOT NULL DEFAULT now(),
    "revoked_at" timestamptz,

    CONSTRAINT "devices_pkey" PRIMARY KEY ("id"),
    CONSTRAINT "devices_public_key_unique" UNIQUE ("public_key"),
    CONSTRAINT "devices_public_key_length" CHECK (octet_length("public_key") = 32)
);

-- CreateTable
CREATE TABLE "sessions" (
    "id" UUID NOT NULL DEFAULT gen_random_uuid(),
    "user_id" UUID NOT NULL,
    "token_hash" bytea NOT NULL,
    "ip_address" inet,
    "user_agent" text,
    "created_at" timestamptz NOT NULL DEFAULT now(),
    "last_used_at" timestamptz NOT NULL DEFAULT now(),
    "expires_at" timestamptz NOT NULL,
    "revoked_at" timestamptz,

    CONSTRAINT "sessions_pkey" PRIMARY KEY ("id"),
    CONSTRAINT "sessions_token_hash_unique" UNIQUE ("token_hash")
);

-- CreateTable
CREATE TABLE "entitlements" (
    "user_id" UUID NOT NULL,
    "plan" text NOT NULL DEFAULT 'free',
    "max_devices" integer NOT NULL DEFAULT 1,
    "retention_days" integer NOT NULL DEFAULT 30,
    "max_bytes" bigint,
    "ai_actions" boolean NOT NULL DEFAULT false,
    "semantic_search" boolean NOT NULL DEFAULT false,
    "updated_at" timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT "entitlements_pkey" PRIMARY KEY ("user_id"),
    CONSTRAINT "entitlements_plan_valid" CHECK (("plan" = ANY (ARRAY['free'::text, 'pro'::text, 'teams'::text]))),
    CONSTRAINT "entitlements_devices_positive" CHECK (("max_devices" >= 1)),
    CONSTRAINT "entitlements_retention_positive" CHECK (("retention_days" >= 1)),
    -- The free tier must NOT carry a byte cap. The server cannot see bytes in
    -- the user's own Drive, so any cap written here would be unenforceable and
    -- the client would have to display a limit the server never checks.
    CONSTRAINT "entitlements_bytes_claimable" CHECK (("max_bytes" IS NULL) OR ("plan" <> 'free'::text))
);

-- CreateTable
CREATE TABLE "blobs" (
    "hash" bytea NOT NULL,
    "user_id" UUID NOT NULL,
    "provider" text NOT NULL,
    "storage_key" text NOT NULL,
    "byte_size" bigint NOT NULL,
    "refcount" integer NOT NULL DEFAULT 1,
    "created_at" timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT "blobs_pk" PRIMARY KEY ("hash", "user_id"),
    CONSTRAINT "blobs_size_positive" CHECK (("byte_size" > 0)),
    CONSTRAINT "blobs_provider_valid" CHECK (("provider" = ANY (ARRAY['drive'::text, 'webdav'::text, 's3'::text, 'r2'::text, 'localfs'::text])))
);

-- CreateTable
CREATE TABLE "ops_index" (
    -- TEXT, not UUID. Op ids are ULIDs (see pkg/op.Op.ID): 26 chars of
    -- Crockford base32. A UUID column rejects every real op id, and casting to
    -- UUID would silently rewrite the id, breaking the signature that covers it.
    "op_id" text NOT NULL,
    "user_id" UUID NOT NULL,
    "device_id" UUID NOT NULL,
    -- entity_id is a UUID (pkg/op.Op.Entity), unlike the op's own id.
    "entity_id" UUID NOT NULL,
    "kind" text NOT NULL,
    "lamport" bigint NOT NULL,
    "byte_size" bigint NOT NULL,
    "created_at" timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT "ops_index_pk" PRIMARY KEY ("user_id", "op_id"),
    CONSTRAINT "ops_index_kind_valid" CHECK (("kind" = ANY (ARRAY['create'::text, 'edit'::text, 'trash'::text, 'pin'::text, 'move'::text, 'rename'::text]))),
    CONSTRAINT "ops_index_size_nonneg" CHECK (("byte_size" >= 0)),
    CONSTRAINT "ops_index_op_id_ulid" CHECK (("op_id" ~ '^[0-9A-HJKMNP-TV-Z]{26}$'::text))
);

-- CreateTable
CREATE TABLE "sync_heads" (
    "user_id" UUID NOT NULL,
    "device_id" UUID NOT NULL,
    "lamport" bigint NOT NULL,
    "latest_segment" text NOT NULL,
    "segment_seq" bigint NOT NULL,
    "updated_at" timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT "sync_heads_pk" PRIMARY KEY ("user_id", "device_id")
);

-- CreateTable
CREATE TABLE "billing" (
    "user_id" UUID NOT NULL,
    "stripe_customer_id" text,
    "stripe_subscription_id" text,
    "plan" text NOT NULL DEFAULT 'free',
    "status" text NOT NULL DEFAULT 'inactive',
    "current_period_end" timestamptz,
    "updated_at" timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT "billing_pkey" PRIMARY KEY ("user_id")
);

-- CreateTable
CREATE TABLE "usage_counters" (
    "user_id" UUID NOT NULL,
    "period_start" date NOT NULL,
    "devices" integer NOT NULL DEFAULT 0,
    "ops" bigint NOT NULL DEFAULT 0,
    "bytes_written" bigint NOT NULL DEFAULT 0,

    CONSTRAINT "usage_counters_pk" PRIMARY KEY ("user_id", "period_start")
);

-- CreateTable
CREATE TABLE "orgs" (
    "id" UUID NOT NULL DEFAULT gen_random_uuid(),
    "name" text NOT NULL,
    "created_at" timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT "orgs_pkey" PRIMARY KEY ("id")
);

-- CreateTable
CREATE TABLE "vaults" (
    "id" UUID NOT NULL DEFAULT gen_random_uuid(),
    "org_id" UUID NOT NULL,
    "name" text NOT NULL,
    "created_at" timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT "vaults_pkey" PRIMARY KEY ("id")
);

-- CreateTable
CREATE TABLE "audit_log" (
    "id" bigserial NOT NULL,
    "org_id" UUID NOT NULL,
    "actor_id" UUID NOT NULL,
    "action" text NOT NULL,
    "target" text NOT NULL,
    "occurred_at" timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT "audit_log_pkey" PRIMARY KEY ("id")
);

-- CreateIndex
CREATE INDEX "sessions_user_id_idx" ON "sessions" ("user_id");

-- CreateIndex
CREATE INDEX "sessions_expires_at_idx" ON "sessions" ("expires_at") WHERE "revoked_at" IS NULL;

-- CreateIndex
CREATE INDEX "devices_user_id_idx" ON "devices" ("user_id") WHERE "revoked_at" IS NULL;

-- CreateIndex
CREATE INDEX "blobs_user_id_idx" ON "blobs" ("user_id");

-- CreateIndex
CREATE INDEX "ops_index_user_created_idx" ON "ops_index" ("user_id", "created_at" DESC);

-- CreateIndex
CREATE INDEX "ops_index_user_entity_idx" ON "ops_index" ("user_id", "entity_id");

-- CreateIndex
CREATE UNIQUE INDEX "billing_stripe_customer_id_key" ON "billing" ("stripe_customer_id");

-- CreateIndex
CREATE UNIQUE INDEX "billing_stripe_subscription_id_key" ON "billing" ("stripe_subscription_id");

-- CreateIndex
CREATE INDEX "audit_log_org_time_idx" ON "audit_log" ("org_id", "occurred_at" DESC);

-- AddForeignKey
ALTER TABLE "devices" ADD CONSTRAINT "devices_user_id_fkey" FOREIGN KEY ("user_id") REFERENCES "users"("id") ON DELETE CASCADE;

-- AddForeignKey
ALTER TABLE "sessions" ADD CONSTRAINT "sessions_user_id_fkey" FOREIGN KEY ("user_id") REFERENCES "users"("id") ON DELETE CASCADE;

-- AddForeignKey
ALTER TABLE "entitlements" ADD CONSTRAINT "entitlements_user_id_fkey" FOREIGN KEY ("user_id") REFERENCES "users"("id") ON DELETE CASCADE;

-- AddForeignKey
ALTER TABLE "blobs" ADD CONSTRAINT "blobs_user_id_fkey" FOREIGN KEY ("user_id") REFERENCES "users"("id") ON DELETE CASCADE;

-- AddForeignKey
ALTER TABLE "ops_index" ADD CONSTRAINT "ops_index_user_id_fkey" FOREIGN KEY ("user_id") REFERENCES "users"("id") ON DELETE CASCADE;

-- AddForeignKey
ALTER TABLE "ops_index" ADD CONSTRAINT "ops_index_device_id_fkey" FOREIGN KEY ("device_id") REFERENCES "devices"("id") ON DELETE CASCADE;

-- AddForeignKey
ALTER TABLE "sync_heads" ADD CONSTRAINT "sync_heads_user_id_fkey" FOREIGN KEY ("user_id") REFERENCES "users"("id") ON DELETE CASCADE;

-- AddForeignKey
ALTER TABLE "sync_heads" ADD CONSTRAINT "sync_heads_device_id_fkey" FOREIGN KEY ("device_id") REFERENCES "devices"("id") ON DELETE CASCADE;

-- AddForeignKey
ALTER TABLE "billing" ADD CONSTRAINT "billing_user_id_fkey" FOREIGN KEY ("user_id") REFERENCES "users"("id") ON DELETE CASCADE;

-- AddForeignKey
ALTER TABLE "usage_counters" ADD CONSTRAINT "usage_counters_user_id_fkey" FOREIGN KEY ("user_id") REFERENCES "users"("id") ON DELETE CASCADE;

-- AddForeignKey
ALTER TABLE "vaults" ADD CONSTRAINT "vaults_org_id_fkey" FOREIGN KEY ("org_id") REFERENCES "orgs"("id") ON DELETE CASCADE;

-- AddForeignKey
ALTER TABLE "audit_log" ADD CONSTRAINT "audit_log_org_id_fkey" FOREIGN KEY ("org_id") REFERENCES "orgs"("id") ON DELETE CASCADE;

-- AddForeignKey
ALTER TABLE "audit_log" ADD CONSTRAINT "audit_log_actor_id_fkey" FOREIGN KEY ("actor_id") REFERENCES "users"("id") ON DELETE CASCADE;
