-- +goose Up
-- Each team's data by day. It is the sum of usage_daily, kept apart because the
-- tunnel server compares it with the plan every few seconds.
CREATE TABLE "usage_team_daily" (
    "team_id" INTEGER NOT NULL,
    "day" VARCHAR(10) NOT NULL,
    "bytes" BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY ("team_id", "day")
);

INSERT INTO "usage_team_daily" ("team_id", "day", "bytes")
SELECT "team_id", "day", SUM("bytes") FROM "usage_daily" GROUP BY "team_id", "day";

-- The period and plan that the owner was last emailed about, at 80% of the
-- plan's data and when it was used up.
ALTER TABLE "team" ADD COLUMN "data_warned_for" VARCHAR(30) NOT NULL DEFAULT '';
ALTER TABLE "team" ADD COLUMN "data_paused_for" VARCHAR(30) NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE "team" DROP COLUMN "data_paused_for";
ALTER TABLE "team" DROP COLUMN "data_warned_for";
DROP TABLE "usage_team_daily";
