-- +goose Up
-- Codes that connect a computer after someone approves it in the browser.
CREATE TABLE "cli_login_code" (
    "id" INTEGER PRIMARY KEY AUTOINCREMENT,
    "code_hash" VARCHAR(64) NOT NULL UNIQUE,
    "secret_hash" VARCHAR(64) NOT NULL,
    "team_user_id" INTEGER NOT NULL REFERENCES "team_users" ("id") ON DELETE CASCADE,
    "expires_at" DATETIME NOT NULL
);

CREATE INDEX "idx_cli_login_code_expires_at" ON "cli_login_code" ("expires_at");

-- +goose Down
DROP TABLE "cli_login_code";
