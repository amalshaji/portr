-- +goose Up
-- Codes that people sign in with, found by the browser that asked for one.
CREATE TABLE "login_code" (
    "id" INTEGER PRIMARY KEY AUTOINCREMENT,
    "attempt_hash" TEXT NOT NULL UNIQUE,
    "email" TEXT NOT NULL,
    "code_hash" TEXT NOT NULL,
    "tries" INTEGER NOT NULL DEFAULT 0,
    "expires_at" DATETIME NOT NULL
);

CREATE INDEX "idx_login_code_expires_at" ON "login_code" ("expires_at");

-- +goose Down
DROP TABLE "login_code";
