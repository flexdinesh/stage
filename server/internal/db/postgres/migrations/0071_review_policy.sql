-- +goose Up
-- Review policy (ADR 0024): whether an agent's done report, or an inferred
-- completion, completes a task or leaves it done for a person to review.
-- A tree has one (existing trees take optional, today's behavior); a task
-- may set its own (NULL = inherit its tree; optional outside a tree).
-- Expand only.
ALTER TABLE task_trees ADD COLUMN review text NOT NULL DEFAULT 'optional' CHECK (review IN ('optional', 'required'));
ALTER TABLE tasks ADD COLUMN review text CHECK (review IN ('optional', 'required'));
