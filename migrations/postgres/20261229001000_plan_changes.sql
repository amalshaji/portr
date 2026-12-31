-- +goose Up
-- A subscription that replaces another one is first charged when the money for
-- the earlier one is used up.
ALTER TABLE "subscription" ADD COLUMN "starts_at" TIMESTAMPTZ;
-- How many emails were sent about the payment that is late now.
ALTER TABLE "subscription" ADD COLUMN "reminders_sent" INTEGER NOT NULL DEFAULT 0;
ALTER TABLE "invoice" ADD COLUMN "refunded_at" TIMESTAMPTZ;
ALTER TABLE "invoice" ADD COLUMN "razorpay_refund_id" VARCHAR(255) NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE "invoice" DROP COLUMN "razorpay_refund_id";
ALTER TABLE "invoice" DROP COLUMN "refunded_at";
ALTER TABLE "subscription" DROP COLUMN "reminders_sent";
ALTER TABLE "subscription" DROP COLUMN "starts_at";
