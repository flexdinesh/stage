-- +goose Up
-- A machine's load by the minute (ADR 0038), kept for a week: the readings'
-- sum, count and peak in percent used, so minutes add up to any longer step.
CREATE TABLE machine_load (
 machine_id INTEGER NOT NULL REFERENCES machines(id),
 at TEXT NOT NULL,
 cpu_sum REAL NOT NULL,
 cpu_count INTEGER NOT NULL,
 cpu_peak REAL NOT NULL,
 memory_sum REAL NOT NULL,
 memory_count INTEGER NOT NULL,
 memory_peak REAL NOT NULL,
 PRIMARY KEY (machine_id, at)
) WITHOUT ROWID;
