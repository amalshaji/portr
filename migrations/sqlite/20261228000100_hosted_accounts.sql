-- +goose Up
CREATE TABLE "email_token" (
    "id" INTEGER PRIMARY KEY AUTOINCREMENT,
    "created_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "email" TEXT NOT NULL,
    "purpose" TEXT NOT NULL,
    "token_hash" TEXT NOT NULL UNIQUE,
    "expires_at" TIMESTAMP NOT NULL,
    "used_at" TIMESTAMP
);

CREATE INDEX "idx_email_token_email" ON "email_token" ("email");
CREATE INDEX "idx_email_token_expires_at" ON "email_token" ("expires_at");

-- Team names stay unique on SQLite, which cannot drop a column constraint
-- without rebuilding the table. Hosted servers are expected to use PostgreSQL.

-- +goose Down
DROP TABLE IF EXISTS "email_token";
