-- alerting context (#14): alert lifecycle, open then resolved once.
-- At most one open alert per (kind, hub_id, node_id): the partial unique
-- index makes opening idempotent. node_id is '' for internet_down.
-- opened_at is when the condition began; resolved_at is NULL while open.
-- No personal data; no foreign keys to other contexts.

-- +goose Up
CREATE TABLE alerts (
    id          bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind        text        NOT NULL CHECK (kind IN ('internet_down', 'power_outage')),
    hub_id      text        NOT NULL CHECK (hub_id ~ '^[a-z0-9][a-z0-9-]{0,62}$'),
    node_id     text        NOT NULL DEFAULT '' CHECK (node_id = '' OR node_id ~ '^[a-z0-9][a-z0-9-]{0,62}$'),
    cause       text        NOT NULL DEFAULT '' CHECK (cause IN ('', 'checks_failing', 'hub_silent')),
    opened_at   timestamptz NOT NULL,
    resolved_at timestamptz,
    CHECK (resolved_at IS NULL OR resolved_at >= opened_at)
);
CREATE UNIQUE INDEX alerts_one_open_idx ON alerts (kind, hub_id, node_id) WHERE resolved_at IS NULL;
CREATE INDEX alerts_resolved_at_idx ON alerts (resolved_at DESC) WHERE resolved_at IS NOT NULL;

-- +goose Down
DROP TABLE alerts;
