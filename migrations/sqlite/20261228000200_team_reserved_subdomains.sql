-- +goose Up
-- A reservation belongs to a team. team_user_id records who made it, and is
-- cleared if that member leaves. SQLite cannot relax a column, so the table is
-- rebuilt. Nothing references it.
CREATE TABLE "subdomain_reservation_new" (
    "id" INTEGER PRIMARY KEY AUTOINCREMENT,
    "subdomain" TEXT NOT NULL,
    "team_id" INTEGER NOT NULL REFERENCES "team" ("id") ON DELETE CASCADE,
    "team_user_id" INTEGER REFERENCES "team_users" ("id") ON DELETE SET NULL,
    "created_at" DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- The join leaves out rows whose member is already gone. They were unreachable
-- and only kept their name from being reserved again.
INSERT INTO "subdomain_reservation_new" ("id", "subdomain", "team_id", "team_user_id", "created_at")
SELECT r."id", r."subdomain", tu."team_id", r."team_user_id", r."created_at"
FROM "subdomain_reservation" r
JOIN "team_users" tu ON tu."id" = r."team_user_id";

DROP TABLE "subdomain_reservation";
ALTER TABLE "subdomain_reservation_new" RENAME TO "subdomain_reservation";

CREATE UNIQUE INDEX "idx_subdomain_reservation_name_unique"
ON "subdomain_reservation" (LOWER("subdomain"));
CREATE INDEX "idx_subdomain_reservation_team_user"
ON "subdomain_reservation" ("team_user_id");
CREATE INDEX "idx_subdomain_reservation_team"
ON "subdomain_reservation" ("team_id");

-- +goose Down
CREATE TABLE "subdomain_reservation_old" (
    "id" INTEGER PRIMARY KEY AUTOINCREMENT,
    "subdomain" TEXT NOT NULL,
    "team_user_id" INTEGER NOT NULL REFERENCES "team_users" ("id") ON DELETE CASCADE,
    "created_at" DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

INSERT INTO "subdomain_reservation_old" ("id", "subdomain", "team_user_id", "created_at")
SELECT "id", "subdomain", "team_user_id", "created_at"
FROM "subdomain_reservation"
WHERE "team_user_id" IS NOT NULL;

DROP TABLE "subdomain_reservation";
ALTER TABLE "subdomain_reservation_old" RENAME TO "subdomain_reservation";

CREATE UNIQUE INDEX "idx_subdomain_reservation_name_unique"
ON "subdomain_reservation" (LOWER("subdomain"));
CREATE INDEX "idx_subdomain_reservation_team_user"
ON "subdomain_reservation" ("team_user_id");
