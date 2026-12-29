-- +goose Up
-- A client that lost its tunnel asked to continue on this connection.
ALTER TABLE "connection" ADD COLUMN "reconnecting" BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose Down
ALTER TABLE "connection" DROP COLUMN "reconnecting";
