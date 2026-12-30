-- +goose Up
-- machines.distro is the Linux distribution the machine reports, its os-release
-- ID ('' unknown or not Linux; ADR 0032). machines.icon_override is the owner's
-- icon, an operating system or a hardware form ('' picks it from what the
-- machine reports). It takes over form_factor_override, which is no longer read
-- or written; a later migration drops it.
ALTER TABLE machines ADD COLUMN distro TEXT NOT NULL DEFAULT '';
ALTER TABLE machines ADD COLUMN icon_override TEXT NOT NULL DEFAULT ''
    CHECK (icon_override IN ('', 'macos', 'arch', 'debian', 'ubuntu', 'windows', 'laptop', 'desktop', 'server'));
UPDATE machines SET icon_override = form_factor_override;
