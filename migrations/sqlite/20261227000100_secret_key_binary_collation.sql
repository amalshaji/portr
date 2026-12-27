-- +goose Up
-- No-op on SQLite. TEXT columns compare with BINARY collation by default, so
-- the equality lookups on team_users.secret_key and session.token are already
-- a constant-time comparison that does not depend on the stored value. This
-- file exists to keep the postgres and sqlite migration sequences aligned; the
-- fix it mirrors lives in the postgres migration of the same name.
SELECT 1;

-- +goose Down
SELECT 1;
