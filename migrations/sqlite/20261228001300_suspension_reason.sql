-- +goose Up
-- Why staff suspended a team. Only staff see it.
ALTER TABLE "team" ADD COLUMN "suspended_reason" TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE "team" DROP COLUMN "suspended_reason";
