-- +goose Up
-- A deleted team keeps its row, and with it its addresses, for 30 days.
ALTER TABLE "team" ADD COLUMN "deleted_at" DATETIME;

-- Members lose their place in the team, and their key, when it is deleted. This
-- is who they were, in case the team is restored.
CREATE TABLE "deleted_team_member" (
    "id" INTEGER PRIMARY KEY AUTOINCREMENT,
    "team_id" INTEGER NOT NULL REFERENCES "team" ("id") ON DELETE CASCADE,
    "user_id" INTEGER NOT NULL REFERENCES "user" ("id") ON DELETE CASCADE,
    "role" VARCHAR(255) NOT NULL
);

CREATE UNIQUE INDEX "idx_deleted_team_member_team_user" ON "deleted_team_member" ("team_id", "user_id");

-- Removing a member also removes their connections.
CREATE INDEX "idx_connection_created_by_id" ON "connection" ("created_by_id");

-- +goose Down
DROP INDEX "idx_connection_created_by_id";
DROP TABLE "deleted_team_member";
-- Without the column, a deleted team would show again without members.
DELETE FROM "team" WHERE "deleted_at" IS NOT NULL;
ALTER TABLE "team" DROP COLUMN "deleted_at";
