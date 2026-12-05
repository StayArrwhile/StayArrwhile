-- Phase 9: System, polish and 1.0.

-- +goose Up
-- A storm warning can be snoozed: it stays dismissed until snoozed_until
-- (unix ms), then opens again if the problem is still there.
ALTER TABLE storm_warnings ADD COLUMN snoozed_until INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE storm_warnings DROP COLUMN snoozed_until;
