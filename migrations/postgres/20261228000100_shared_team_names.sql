-- +goose Up
-- Unrelated teams on a hosted server may share a name. The slug stays unique,
-- and self-hosted servers still refuse duplicate names in the application.
ALTER TABLE "team" DROP CONSTRAINT IF EXISTS "team_name_key";

-- +goose Down
ALTER TABLE "team" ADD CONSTRAINT "team_name_key" UNIQUE ("name");
