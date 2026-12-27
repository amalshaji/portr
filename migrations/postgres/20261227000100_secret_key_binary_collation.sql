-- +goose Up
-- team_users.secret_key and session.token are looked up by equality against
-- attacker-supplied values. On a stock PostgreSQL install these columns use
-- the database default collation, under which string comparison is not
-- constant time. Pin them to the binary "C" collation so the comparison does
-- not depend on the stored value. This rewrites the columns and rebuilds their
-- unique indexes with the new collation.
ALTER TABLE "team_users" ALTER COLUMN "secret_key" TYPE text COLLATE "C";
ALTER TABLE "session" ALTER COLUMN "token" TYPE text COLLATE "C";

-- +goose Down
ALTER TABLE "team_users" ALTER COLUMN "secret_key" TYPE text COLLATE "default";
ALTER TABLE "session" ALTER COLUMN "token" TYPE text COLLATE "default";
