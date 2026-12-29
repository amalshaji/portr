-- +goose Up
-- An owner's open request that another member becomes the owner.
CREATE TABLE "team_handover" (
    "id" INTEGER PRIMARY KEY AUTOINCREMENT,
    "created_at" DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "team_id" INTEGER NOT NULL UNIQUE REFERENCES "team" ("id") ON DELETE CASCADE,
    "team_user_id" INTEGER NOT NULL REFERENCES "team_users" ("id") ON DELETE CASCADE,
    "expires_at" DATETIME NOT NULL
);
-- The member who becomes the owner when this subscription is paid.
ALTER TABLE "subscription" ADD COLUMN "new_owner_id" INTEGER;

-- +goose Down
ALTER TABLE "subscription" DROP COLUMN "new_owner_id";
DROP TABLE "team_handover";
