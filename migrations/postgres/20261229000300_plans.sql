-- +goose Up
-- What each plan costs and allows. Only hosted servers use it. Prices are in
-- paise.
CREATE TABLE "plan" (
    "id" VARCHAR(20) PRIMARY KEY,
    "name" VARCHAR(50) NOT NULL,
    "monthly_price" INTEGER NOT NULL,
    "max_people" INTEGER NOT NULL,
    "max_http_tunnels" INTEGER NOT NULL,
    "max_tcp_tunnels" INTEGER NOT NULL,
    "max_custom_domains" INTEGER NOT NULL,
    "max_data_gb" INTEGER NOT NULL
);

INSERT INTO "plan" VALUES
    ('solo', 'Solo', 9900, 1, 3, 1, 1, 10),
    ('team', 'Team', 49900, 10, 20, 5, 1, 50);

-- A plan that staff gave a team without a payment.
ALTER TABLE "team" ADD COLUMN "given_plan" VARCHAR(20) NOT NULL DEFAULT '';
ALTER TABLE "team" ADD COLUMN "given_plan_until" TIMESTAMPTZ;

-- +goose Down
ALTER TABLE "team" DROP COLUMN "given_plan_until";
ALTER TABLE "team" DROP COLUMN "given_plan";
DROP TABLE "plan";
