-- +goose Up
-- Invites that nobody has accepted yet. Accepting or cancelling deletes one.
CREATE TABLE "team_invite" (
    "id" INTEGER PRIMARY KEY AUTOINCREMENT,
    "created_at" DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "team_id" INTEGER NOT NULL REFERENCES "team" ("id") ON DELETE CASCADE,
    "email" VARCHAR(255) NOT NULL,
    "role" VARCHAR(20) NOT NULL,
    "invited_by_id" INTEGER REFERENCES "user" ("id") ON DELETE SET NULL,
    "token_hash" VARCHAR(64) NOT NULL UNIQUE,
    "expires_at" DATETIME NOT NULL
);

CREATE UNIQUE INDEX "idx_team_invite_team_email" ON "team_invite" ("team_id", "email");

-- +goose Down
DROP TABLE "team_invite";
