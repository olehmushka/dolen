-- Baseline: creates goose's version table and nothing else.
-- Bounded contexts add their tables in later numbered files.

-- +goose Up
SELECT 1;

-- +goose Down
SELECT 1;
