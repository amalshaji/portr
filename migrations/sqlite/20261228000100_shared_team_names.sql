-- +goose Up
-- Team names stay unique on SQLite, which cannot drop a column constraint
-- without rebuilding the table. Hosted servers are expected to use PostgreSQL.
SELECT 1;

-- +goose Down
SELECT 1;
