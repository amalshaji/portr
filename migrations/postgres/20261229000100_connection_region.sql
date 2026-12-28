-- +goose Up
-- The region whose server runs the tunnel. Empty on servers without a region.
ALTER TABLE "connection" ADD COLUMN "region" TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE "connection" DROP COLUMN "region";
