-- +goose Up
-- Mitigates a non-constant-time comparison of a secret key.
ALTER TABLE "team_users" ALTER COLUMN "secret_key" TYPE text COLLATE "C";
ALTER TABLE "session" ALTER COLUMN "token" TYPE text COLLATE "C";

-- +goose Down
ALTER TABLE "team_users" ALTER COLUMN "secret_key" TYPE text COLLATE "default";
ALTER TABLE "session" ALTER COLUMN "token" TYPE text COLLATE "default";
