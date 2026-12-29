-- +goose Up
-- Who can open TCP tunnels: everyone in the team, or only owners and admins.
ALTER TABLE "team" ADD COLUMN "tcp_access" VARCHAR(20) NOT NULL DEFAULT 'everyone';

-- +goose Down
ALTER TABLE "team" DROP COLUMN "tcp_access";
