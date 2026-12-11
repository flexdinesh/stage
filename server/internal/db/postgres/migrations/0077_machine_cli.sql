-- +goose Up
-- machines.cli is the Stage CLI name on the machine's PATH as its worker
-- last reported it (Stage-Worker-CLI; '' unknown). Settings names it in the
-- commands that bring an offline worker back.
ALTER TABLE machines ADD COLUMN cli text NOT NULL DEFAULT '';
