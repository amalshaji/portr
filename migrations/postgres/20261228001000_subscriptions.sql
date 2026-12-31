-- +goose Up
-- What Razorpay's messages say about each team's subscription. Both tables keep
-- their rows when a team is deleted, because payments have to stay on record.
CREATE TABLE "subscription" (
    "id" SERIAL PRIMARY KEY,
    "created_at" TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "team_id" INTEGER NOT NULL,
    "razorpay_id" VARCHAR(64) NOT NULL UNIQUE,
    "plan" VARCHAR(20) NOT NULL,
    "status" VARCHAR(20) NOT NULL,
    "status_at" TIMESTAMPTZ NOT NULL,
    "paid_until" TIMESTAMPTZ
);

CREATE INDEX "idx_subscription_team_id" ON "subscription" ("team_id");

-- One row for each payment taken.
CREATE TABLE "invoice" (
    "id" SERIAL PRIMARY KEY,
    "created_at" TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "team_id" INTEGER NOT NULL,
    "subscription_id" INTEGER NOT NULL REFERENCES "subscription" ("id"),
    "razorpay_payment_id" VARCHAR(64) NOT NULL UNIQUE,
    "razorpay_invoice_id" VARCHAR(64) NOT NULL DEFAULT '',
    "plan" VARCHAR(20) NOT NULL,
    "amount" INTEGER NOT NULL,
    "currency" VARCHAR(3) NOT NULL,
    "method" VARCHAR(20) NOT NULL DEFAULT '',
    "period_start" TIMESTAMPTZ,
    "period_end" TIMESTAMPTZ,
    "paid_at" TIMESTAMPTZ NOT NULL
);

CREATE INDEX "idx_invoice_team_id" ON "invoice" ("team_id");

-- +goose Down
DROP TABLE "invoice";
DROP TABLE "subscription";
