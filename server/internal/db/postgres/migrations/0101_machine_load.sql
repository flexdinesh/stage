-- +goose Up
-- A machine's load by the minute (ADR 0038), kept for a week: the readings'
-- sum, count and peak in percent used, so minutes add up to any longer step.
CREATE TABLE machine_load (
 machine_id bigint NOT NULL REFERENCES machines(id),
 at timestamptz NOT NULL,
 cpu_sum double precision NOT NULL,
 cpu_count integer NOT NULL,
 cpu_peak double precision NOT NULL,
 memory_sum double precision NOT NULL,
 memory_count integer NOT NULL,
 memory_peak double precision NOT NULL,
 PRIMARY KEY (machine_id, at)
);
