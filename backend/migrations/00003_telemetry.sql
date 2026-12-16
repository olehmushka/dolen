-- telemetry context (#13): v0 messages from api/v0, one table per kind.
-- msg_id is the primary key, so a redelivered or replayed message is stored
-- once. Only validated fields are stored; unknown payload fields are dropped.
-- ts is the producer's clock, received_at the backend's. No personal data.
-- No foreign keys to the devices tables: contexts stay independent.

-- +goose Up
CREATE TABLE heartbeats (
    msg_id        uuid        PRIMARY KEY,
    hub_id        text        NOT NULL CHECK (hub_id ~ '^[a-z0-9][a-z0-9-]{0,62}$'),
    ts            timestamptz NOT NULL,
    received_at   timestamptz NOT NULL,
    agent_version text        NOT NULL CHECK (char_length(agent_version) BETWEEN 1 AND 64),
    uptime_s      bigint      NOT NULL CHECK (uptime_s >= 0),
    buffered      bigint      CHECK (buffered >= 0)
);
CREATE INDEX heartbeats_hub_ts_idx ON heartbeats (hub_id, ts);

CREATE TABLE network_checks (
    msg_id      uuid             PRIMARY KEY,
    hub_id      text             NOT NULL CHECK (hub_id ~ '^[a-z0-9][a-z0-9-]{0,62}$'),
    ts          timestamptz      NOT NULL,
    received_at timestamptz      NOT NULL,
    check_kind  text             NOT NULL CHECK (check_kind IN ('ping', 'dns')),
    target      text             NOT NULL CHECK (char_length(target) BETWEEN 1 AND 253),
    ok          boolean          NOT NULL,
    latency_ms  double precision CHECK (latency_ms >= 0),
    error       text             CHECK (char_length(error) <= 256)
);
CREATE INDEX network_checks_hub_ts_idx ON network_checks (hub_id, ts);

CREATE TABLE power_readings (
    msg_id        uuid             PRIMARY KEY,
    hub_id        text             NOT NULL CHECK (hub_id ~ '^[a-z0-9][a-z0-9-]{0,62}$'),
    node_id       text             NOT NULL CHECK (node_id ~ '^[a-z0-9][a-z0-9-]{0,62}$'),
    ts            timestamptz      NOT NULL,
    received_at   timestamptz      NOT NULL,
    mains_present boolean          NOT NULL,
    power_w       double precision NOT NULL CHECK (power_w >= 0),
    current_a     double precision CHECK (current_a >= 0),
    voltage_v     double precision CHECK (voltage_v >= 0)
);
CREATE INDEX power_readings_hub_node_ts_idx ON power_readings (hub_id, node_id, ts);

CREATE TABLE power_outages (
    msg_id      uuid        PRIMARY KEY,
    hub_id      text        NOT NULL CHECK (hub_id ~ '^[a-z0-9][a-z0-9-]{0,62}$'),
    node_id     text        NOT NULL CHECK (node_id ~ '^[a-z0-9][a-z0-9-]{0,62}$'),
    ts          timestamptz NOT NULL,
    received_at timestamptz NOT NULL,
    state       text        NOT NULL CHECK (state IN ('started', 'ended')),
    started_at  timestamptz NOT NULL,
    ended_at    timestamptz,
    CHECK (state = 'started' OR ended_at IS NOT NULL),
    CHECK (ended_at IS NULL OR ended_at >= started_at)
);
CREATE INDEX power_outages_hub_node_ts_idx ON power_outages (hub_id, node_id, ts);

-- +goose Down
DROP TABLE power_outages;
DROP TABLE power_readings;
DROP TABLE network_checks;
DROP TABLE heartbeats;
