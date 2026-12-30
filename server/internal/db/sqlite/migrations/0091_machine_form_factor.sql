-- +goose Up
-- machines.form_factor is the hardware form the machine reports (ADR 0032;
-- '' unknown). machines.form_factor_override is the owner's choice ('' shows
-- the reported one).
ALTER TABLE machines ADD COLUMN form_factor TEXT NOT NULL DEFAULT ''
    CHECK (form_factor IN ('', 'laptop', 'desktop', 'server'));
ALTER TABLE machines ADD COLUMN form_factor_override TEXT NOT NULL DEFAULT ''
    CHECK (form_factor_override IN ('', 'laptop', 'desktop', 'server'));
