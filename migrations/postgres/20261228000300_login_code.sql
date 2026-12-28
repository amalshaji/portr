-- +goose Up
-- Codes that people sign in with, found by the browser that asked for one.
CREATE TABLE "login_code" (
    "id" SERIAL PRIMARY KEY,
    "attempt_hash" VARCHAR(64) NOT NULL UNIQUE,
    "email" VARCHAR(255) NOT NULL,
    "code_hash" VARCHAR(64) NOT NULL,
    "tries" INTEGER NOT NULL DEFAULT 0,
    "expires_at" TIMESTAMPTZ NOT NULL
);

CREATE INDEX "idx_login_code_expires_at" ON "login_code" ("expires_at");

-- +goose Down
DROP TABLE "login_code";
