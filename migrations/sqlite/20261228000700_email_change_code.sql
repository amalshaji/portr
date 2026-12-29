-- +goose Up
-- Set on codes that change the email address of a signed-in user. These codes
-- cannot be used to sign in.
ALTER TABLE "login_code" ADD COLUMN "user_id" INTEGER;

-- +goose Down
DELETE FROM "login_code" WHERE "user_id" IS NOT NULL;
ALTER TABLE "login_code" DROP COLUMN "user_id";
