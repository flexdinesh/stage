-- +goose Up
-- Worker update policy per machine: off (never), notify (report only) or
-- auto (worker updates itself). Existing machines take notify.
ALTER TABLE machines ADD COLUMN update_policy TEXT NOT NULL DEFAULT 'notify' CHECK (update_policy IN ('off', 'notify', 'auto'));
