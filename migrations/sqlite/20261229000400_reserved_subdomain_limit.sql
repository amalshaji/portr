-- +goose Up
-- Staff can raise the hosted server's limit on reserved names for one team.
ALTER TABLE "team" ADD COLUMN "reserved_subdomain_limit" INTEGER;

-- +goose Down
ALTER TABLE "team" DROP COLUMN "reserved_subdomain_limit";
