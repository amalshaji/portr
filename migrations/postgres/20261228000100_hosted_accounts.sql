-- +goose Up
CREATE TABLE "email_token" (
    "id" SERIAL PRIMARY KEY,
    "created_at" TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "email" TEXT NOT NULL,
    "purpose" TEXT NOT NULL,
    "token_hash" TEXT COLLATE "C" NOT NULL UNIQUE,
    "expires_at" TIMESTAMPTZ NOT NULL,
    "used_at" TIMESTAMPTZ
);

CREATE INDEX "idx_email_token_email" ON "email_token" ("email");
CREATE INDEX "idx_email_token_expires_at" ON "email_token" ("expires_at");

-- Unrelated teams on a hosted server may share a name. The slug stays unique,
-- and self-hosted servers still reject duplicate names in the application.
ALTER TABLE "team" DROP CONSTRAINT IF EXISTS "team_name_key";

-- +goose Down
ALTER TABLE "team" ADD CONSTRAINT "team_name_key" UNIQUE ("name");

DROP TABLE IF EXISTS "email_token";
