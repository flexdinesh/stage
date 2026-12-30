-- +goose Up
-- Widen the machine color presets from four to twelve. Saved colors stay.
ALTER TABLE machines DROP CONSTRAINT machines_auto_color_check;
ALTER TABLE machines ADD CONSTRAINT machines_auto_color_check
    CHECK (auto_color IN ('violet', 'copper', 'berry', 'denim', 'coral', 'amber',
        'lime', 'fern', 'mint', 'lagoon', 'sky', 'orchid'));
ALTER TABLE machines DROP CONSTRAINT machines_color_override_check;
ALTER TABLE machines ADD CONSTRAINT machines_color_override_check
    CHECK (color_override IN ('', 'violet', 'copper', 'berry', 'denim', 'coral', 'amber',
        'lime', 'fern', 'mint', 'lagoon', 'sky', 'orchid'));
