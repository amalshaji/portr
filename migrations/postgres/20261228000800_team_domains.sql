-- +goose Up
ALTER TABLE "team" ADD COLUMN "auto_signup" BOOLEAN NOT NULL DEFAULT FALSE;

-- Email domains whose people may join a team without an invite. A domain counts
-- only while its DNS record is found.
CREATE TABLE "team_domain" (
    "id" SERIAL PRIMARY KEY,
    "created_at" TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "team_id" INTEGER NOT NULL REFERENCES "team" ("id") ON DELETE CASCADE,
    "domain" VARCHAR(253) NOT NULL,
    "token" VARCHAR(64) NOT NULL,
    "found_at" TIMESTAMPTZ,
    "checked_at" TIMESTAMPTZ
);

CREATE UNIQUE INDEX "idx_team_domain_team_domain" ON "team_domain" ("team_id", "domain");
CREATE INDEX "idx_team_domain_domain" ON "team_domain" ("domain");

-- People that a team removed. They need an invite to come back.
CREATE TABLE "team_removal" (
    "id" SERIAL PRIMARY KEY,
    "created_at" TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "team_id" INTEGER NOT NULL REFERENCES "team" ("id") ON DELETE CASCADE,
    "user_id" INTEGER NOT NULL REFERENCES "user" ("id") ON DELETE CASCADE
);

CREATE UNIQUE INDEX "idx_team_removal_team_user" ON "team_removal" ("team_id", "user_id");

-- The address that the person showed to be theirs in this session, and when.
ALTER TABLE "session" ADD COLUMN "proved_email" VARCHAR(255) NOT NULL DEFAULT '';
ALTER TABLE "session" ADD COLUMN "proved_at" TIMESTAMPTZ;

-- +goose Down
ALTER TABLE "session" DROP COLUMN "proved_at";
ALTER TABLE "session" DROP COLUMN "proved_email";
DROP TABLE "team_removal";
DROP TABLE "team_domain";
ALTER TABLE "team" DROP COLUMN "auto_signup";
