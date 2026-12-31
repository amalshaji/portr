-- +goose Up
-- The address that a removed person had. Another account with it needs an invite
-- too.
ALTER TABLE "team_removal" ADD COLUMN "email" VARCHAR(255) NOT NULL DEFAULT '';

UPDATE "team_removal" SET "email" = (SELECT LOWER("user"."email") FROM "user" WHERE "user"."id" = "team_removal"."user_id");

-- +goose Down
ALTER TABLE "team_removal" DROP COLUMN "email";
