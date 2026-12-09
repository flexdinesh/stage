-- +goose Up
-- Machine identity (ADR 0032). machines.fingerprint is the worker host's
-- fingerprint (an HMAC of its OS machine id and Stage identity; '' when the
-- host has none): a join with the fingerprint of a removed machine restores
-- that row, so a machine keeps its id across leave and join. machines.os is
-- the OS the machine reports (macos | linux | other; '' unknown).
-- pairing_codes.target_machine_id names the removed machine a code re-pairs.
ALTER TABLE machines ADD COLUMN fingerprint TEXT NOT NULL DEFAULT '';
ALTER TABLE machines ADD COLUMN os TEXT NOT NULL DEFAULT '' CHECK (os IN ('', 'macos', 'linux', 'other'));
CREATE UNIQUE INDEX machines_fingerprint_idx ON machines(fingerprint) WHERE fingerprint <> '';
ALTER TABLE pairing_codes ADD COLUMN target_machine_id INTEGER REFERENCES machines(id);
