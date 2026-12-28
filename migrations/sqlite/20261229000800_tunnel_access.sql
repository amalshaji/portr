-- +goose Up
-- Who can open the team's HTTP tunnels: anyone (public), or only its members
-- (team). A reserved subdomain can have a rule of its own. Empty follows the team.
ALTER TABLE "team" ADD COLUMN "tunnel_access" VARCHAR(20) NOT NULL DEFAULT 'public';
ALTER TABLE "subdomain_reservation" ADD COLUMN "access" VARCHAR(20) NOT NULL DEFAULT '';

-- One-time codes that tell a tunnel who its visitor is.
CREATE TABLE "tunnel_login_code" (
    "id" INTEGER PRIMARY KEY AUTOINCREMENT,
    "code_hash" VARCHAR(64) NOT NULL UNIQUE,
    "challenge" VARCHAR(64) NOT NULL,
    "host" VARCHAR(255) NOT NULL,
    "team_id" INTEGER NOT NULL REFERENCES "team" ("id") ON DELETE CASCADE,
    "user_id" INTEGER NOT NULL REFERENCES "user" ("id") ON DELETE CASCADE,
    "expires_at" DATETIME NOT NULL
);

CREATE INDEX "idx_tunnel_login_code_expires_at" ON "tunnel_login_code" ("expires_at");

-- Secrets that the server made for itself.
CREATE TABLE "server_key" (
    "name" VARCHAR(50) PRIMARY KEY,
    "value" VARCHAR(255) NOT NULL
);

-- +goose Down
DROP TABLE "server_key";
DROP TABLE "tunnel_login_code";
ALTER TABLE "subdomain_reservation" DROP COLUMN "access";
ALTER TABLE "team" DROP COLUMN "tunnel_access";
