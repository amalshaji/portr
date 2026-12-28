-- +goose Up
-- Addresses of customers that open one of their team's reserved subdomains.
CREATE TABLE "custom_domain" (
    "id" SERIAL PRIMARY KEY,
    "created_at" TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "team_id" INTEGER NOT NULL REFERENCES "team" ("id") ON DELETE CASCADE,
    "domain" VARCHAR(253) NOT NULL,
    "reservation_id" INTEGER REFERENCES "subdomain_reservation" ("id") ON DELETE SET NULL,
    "token" VARCHAR(63) NOT NULL UNIQUE,
    "verified_at" TIMESTAMPTZ,
    "failing_since" TIMESTAMPTZ,
    "checked_at" TIMESTAMPTZ
);

CREATE UNIQUE INDEX "idx_custom_domain_team_domain" ON "custom_domain" ("team_id", "domain");
-- Many teams can ask for an address, but only one can have it.
CREATE UNIQUE INDEX "idx_custom_domain_verified" ON "custom_domain" ("domain") WHERE "verified_at" IS NOT NULL;

-- +goose Down
DROP TABLE "custom_domain";
