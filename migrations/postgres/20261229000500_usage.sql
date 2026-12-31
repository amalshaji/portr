-- +goose Up
-- What tunnels carried, by team, address and person. Counts only, never
-- contents or anything about visitors. The address is empty for TCP tunnels,
-- and * where a team's whole day was merged into one row. The ms_ columns count
-- requests by the time to the first byte of the answer.
CREATE TABLE "usage_daily" (
    "team_id" INTEGER NOT NULL,
    "day" VARCHAR(10) NOT NULL,
    "address" VARCHAR(255) NOT NULL,
    "user_id" INTEGER NOT NULL,
    "requests" BIGINT NOT NULL DEFAULT 0,
    "status_2xx" BIGINT NOT NULL DEFAULT 0,
    "status_3xx" BIGINT NOT NULL DEFAULT 0,
    "status_4xx" BIGINT NOT NULL DEFAULT 0,
    "status_5xx" BIGINT NOT NULL DEFAULT 0,
    "failures" BIGINT NOT NULL DEFAULT 0,
    "bytes" BIGINT NOT NULL DEFAULT 0,
    "ms_25" BIGINT NOT NULL DEFAULT 0,
    "ms_50" BIGINT NOT NULL DEFAULT 0,
    "ms_100" BIGINT NOT NULL DEFAULT 0,
    "ms_200" BIGINT NOT NULL DEFAULT 0,
    "ms_400" BIGINT NOT NULL DEFAULT 0,
    "ms_800" BIGINT NOT NULL DEFAULT 0,
    "ms_1600" BIGINT NOT NULL DEFAULT 0,
    "ms_3200" BIGINT NOT NULL DEFAULT 0,
    "ms_6400" BIGINT NOT NULL DEFAULT 0,
    "ms_more" BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY ("team_id", "day", "address", "user_id")
);

-- The clean-up looks for old rows of every team.
CREATE INDEX "idx_usage_daily_day" ON "usage_daily" ("day");

-- The same by hour, for the last two days.
CREATE TABLE "usage_hourly" (
    "team_id" INTEGER NOT NULL,
    "hour" TIMESTAMPTZ NOT NULL,
    "address" VARCHAR(255) NOT NULL,
    "user_id" INTEGER NOT NULL,
    "requests" BIGINT NOT NULL DEFAULT 0,
    "status_2xx" BIGINT NOT NULL DEFAULT 0,
    "status_3xx" BIGINT NOT NULL DEFAULT 0,
    "status_4xx" BIGINT NOT NULL DEFAULT 0,
    "status_5xx" BIGINT NOT NULL DEFAULT 0,
    "failures" BIGINT NOT NULL DEFAULT 0,
    "bytes" BIGINT NOT NULL DEFAULT 0,
    "ms_25" BIGINT NOT NULL DEFAULT 0,
    "ms_50" BIGINT NOT NULL DEFAULT 0,
    "ms_100" BIGINT NOT NULL DEFAULT 0,
    "ms_200" BIGINT NOT NULL DEFAULT 0,
    "ms_400" BIGINT NOT NULL DEFAULT 0,
    "ms_800" BIGINT NOT NULL DEFAULT 0,
    "ms_1600" BIGINT NOT NULL DEFAULT 0,
    "ms_3200" BIGINT NOT NULL DEFAULT 0,
    "ms_6400" BIGINT NOT NULL DEFAULT 0,
    "ms_more" BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY ("team_id", "hour", "address", "user_id")
);

CREATE INDEX "idx_usage_hourly_hour" ON "usage_hourly" ("hour");

-- +goose Down
DROP TABLE "usage_hourly";
DROP TABLE "usage_daily";
