-- devices context (#12): hubs and their power nodes, with last-seen times.
-- Ids are opaque generated ids (api/v0 deviceId); no personal data.

-- +goose Up
CREATE TABLE hubs (
    id            text        PRIMARY KEY CHECK (id ~ '^[a-z0-9][a-z0-9-]{0,62}$'),
    first_seen_at timestamptz NOT NULL,
    last_seen_at  timestamptz NOT NULL,
    CHECK (last_seen_at >= first_seen_at)
);

CREATE INDEX hubs_last_seen_at_idx ON hubs (last_seen_at);

CREATE TABLE nodes (
    hub_id        text        NOT NULL REFERENCES hubs (id) ON DELETE CASCADE,
    id            text        NOT NULL CHECK (id ~ '^[a-z0-9][a-z0-9-]{0,62}$'),
    first_seen_at timestamptz NOT NULL,
    last_seen_at  timestamptz NOT NULL,
    PRIMARY KEY (hub_id, id),
    CHECK (last_seen_at >= first_seen_at)
);

-- +goose Down
DROP TABLE nodes;
DROP TABLE hubs;
