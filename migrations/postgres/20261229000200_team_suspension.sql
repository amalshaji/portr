-- +goose Up
-- Set while a hosted team may not run tunnels.
ALTER TABLE "team" ADD COLUMN "suspended_at" TIMESTAMPTZ;

-- +goose Down
ALTER TABLE "team" DROP COLUMN "suspended_at";
