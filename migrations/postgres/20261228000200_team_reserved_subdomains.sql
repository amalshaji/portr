-- +goose Up
-- A reservation belongs to a team. team_user_id records who made it, and is
-- cleared if that member leaves.
ALTER TABLE "subdomain_reservation" ADD COLUMN "team_id" INTEGER REFERENCES "team" ("id") ON DELETE CASCADE;

UPDATE "subdomain_reservation"
SET "team_id" = "team_users"."team_id"
FROM "team_users"
WHERE "team_users"."id" = "subdomain_reservation"."team_user_id";

ALTER TABLE "subdomain_reservation" ALTER COLUMN "team_id" SET NOT NULL;
ALTER TABLE "subdomain_reservation" ALTER COLUMN "team_user_id" DROP NOT NULL;
ALTER TABLE "subdomain_reservation" DROP CONSTRAINT "subdomain_reservation_team_user_id_fkey";
ALTER TABLE "subdomain_reservation" ADD CONSTRAINT "subdomain_reservation_team_user_id_fkey"
    FOREIGN KEY ("team_user_id") REFERENCES "team_users" ("id") ON DELETE SET NULL;

CREATE INDEX "idx_subdomain_reservation_team" ON "subdomain_reservation" ("team_id");

-- +goose Down
DELETE FROM "subdomain_reservation" WHERE "team_user_id" IS NULL;
ALTER TABLE "subdomain_reservation" DROP CONSTRAINT "subdomain_reservation_team_user_id_fkey";
ALTER TABLE "subdomain_reservation" ADD CONSTRAINT "subdomain_reservation_team_user_id_fkey"
    FOREIGN KEY ("team_user_id") REFERENCES "team_users" ("id") ON DELETE CASCADE;
ALTER TABLE "subdomain_reservation" ALTER COLUMN "team_user_id" SET NOT NULL;
ALTER TABLE "subdomain_reservation" DROP COLUMN "team_id";
