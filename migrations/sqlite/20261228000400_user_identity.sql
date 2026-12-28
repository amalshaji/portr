-- +goose Up
-- One row for each GitHub or Google account that someone signs in with.
CREATE TABLE "user_identity" (
    "id" INTEGER PRIMARY KEY AUTOINCREMENT,
    "created_at" DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "user_id" INTEGER NOT NULL REFERENCES "user" ("id") ON DELETE CASCADE,
    "provider" VARCHAR(20) NOT NULL,
    "provider_user_id" VARCHAR(255) NOT NULL,
    "email" VARCHAR(255) NOT NULL DEFAULT '',
    "name" VARCHAR(255) NOT NULL DEFAULT '',
    "avatar_url" TEXT NOT NULL DEFAULT '',
    UNIQUE ("provider", "provider_user_id"),
    UNIQUE ("user_id", "provider")
);

-- The access tokens are not copied, because nothing uses them. SQLite can hold
-- rows of deleted users.
INSERT INTO "user_identity" ("created_at", "user_id", "provider", "provider_user_id", "avatar_url")
SELECT "created_at", "user_id", 'github', CAST("github_id" AS TEXT), "github_avatar_url"
FROM "githubuser"
WHERE "user_id" IN (SELECT "id" FROM "user");

DROP TABLE "githubuser";

-- An account that is connected once the emailed code is entered.
ALTER TABLE "login_code" ADD COLUMN "account_provider" VARCHAR(20) NOT NULL DEFAULT '';
ALTER TABLE "login_code" ADD COLUMN "account_id" VARCHAR(255) NOT NULL DEFAULT '';
ALTER TABLE "login_code" ADD COLUMN "account_email" VARCHAR(255) NOT NULL DEFAULT '';
ALTER TABLE "login_code" ADD COLUMN "account_name" VARCHAR(255) NOT NULL DEFAULT '';
ALTER TABLE "login_code" ADD COLUMN "account_avatar_url" TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE "login_code" DROP COLUMN "account_avatar_url";
ALTER TABLE "login_code" DROP COLUMN "account_name";
ALTER TABLE "login_code" DROP COLUMN "account_email";
ALTER TABLE "login_code" DROP COLUMN "account_id";
ALTER TABLE "login_code" DROP COLUMN "account_provider";

CREATE TABLE "githubuser" (
    "id" INTEGER PRIMARY KEY AUTOINCREMENT,
    "created_at" DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "github_id" BIGINT NOT NULL UNIQUE,
    "github_access_token" TEXT NOT NULL,
    "github_avatar_url" TEXT NOT NULL,
    "user_id" INTEGER NOT NULL UNIQUE REFERENCES "user" ("id") ON DELETE CASCADE
);
CREATE INDEX "idx_githubuser_github_id" ON "githubuser" ("github_id");

INSERT INTO "githubuser" ("created_at", "github_id", "github_access_token", "github_avatar_url", "user_id")
SELECT "created_at", CAST("provider_user_id" AS BIGINT), '', "avatar_url", "user_id"
FROM "user_identity"
WHERE "provider" = 'github';

DROP TABLE "user_identity";
