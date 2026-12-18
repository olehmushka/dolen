-- homes context (#51, ADR 0006 data model): homes, home groups, and home_id
-- on every table with device data.
-- Ids are UUIDv7 from Postgres uuidv7(). No name or address columns
-- (checklist P1): labels come with the M3 login ADR.
-- A home has zero or one home group; a home group has zero or one parent.
-- The homes app layer refuses cycles and nesting deeper than 4 levels.
-- The migration creates one default home and gives it to every existing row.

-- +goose Up
CREATE TABLE home_groups (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    parent_id  uuid        REFERENCES home_groups (id) ON DELETE RESTRICT,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (parent_id <> id)
);
CREATE INDEX home_groups_parent_id_idx ON home_groups (parent_id);

CREATE TABLE homes (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    group_id   uuid        REFERENCES home_groups (id) ON DELETE RESTRICT,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX homes_group_id_idx ON homes (group_id);

INSERT INTO homes DEFAULT VALUES;

ALTER TABLE hubs           ADD COLUMN home_id uuid;
ALTER TABLE nodes          ADD COLUMN home_id uuid;
ALTER TABLE heartbeats     ADD COLUMN home_id uuid;
ALTER TABLE network_checks ADD COLUMN home_id uuid;
ALTER TABLE power_readings ADD COLUMN home_id uuid;
ALTER TABLE power_outages  ADD COLUMN home_id uuid;
ALTER TABLE alerts         ADD COLUMN home_id uuid;

UPDATE hubs           SET home_id = (SELECT id FROM homes);
UPDATE nodes          SET home_id = (SELECT id FROM homes);
UPDATE heartbeats     SET home_id = (SELECT id FROM homes);
UPDATE network_checks SET home_id = (SELECT id FROM homes);
UPDATE power_readings SET home_id = (SELECT id FROM homes);
UPDATE power_outages  SET home_id = (SELECT id FROM homes);
UPDATE alerts         SET home_id = (SELECT id FROM homes);

ALTER TABLE hubs           ALTER COLUMN home_id SET NOT NULL, ADD FOREIGN KEY (home_id) REFERENCES homes (id) ON DELETE RESTRICT;
ALTER TABLE nodes          ALTER COLUMN home_id SET NOT NULL, ADD FOREIGN KEY (home_id) REFERENCES homes (id) ON DELETE RESTRICT;
ALTER TABLE heartbeats     ALTER COLUMN home_id SET NOT NULL, ADD FOREIGN KEY (home_id) REFERENCES homes (id) ON DELETE RESTRICT;
ALTER TABLE network_checks ALTER COLUMN home_id SET NOT NULL, ADD FOREIGN KEY (home_id) REFERENCES homes (id) ON DELETE RESTRICT;
ALTER TABLE power_readings ALTER COLUMN home_id SET NOT NULL, ADD FOREIGN KEY (home_id) REFERENCES homes (id) ON DELETE RESTRICT;
ALTER TABLE power_outages  ALTER COLUMN home_id SET NOT NULL, ADD FOREIGN KEY (home_id) REFERENCES homes (id) ON DELETE RESTRICT;
ALTER TABLE alerts         ALTER COLUMN home_id SET NOT NULL, ADD FOREIGN KEY (home_id) REFERENCES homes (id) ON DELETE RESTRICT;

-- Lists per home (row D) start from hubs, nodes and alerts. Telemetry rows
-- are read by hub_id, whose indexes already exist.
CREATE INDEX hubs_home_id_idx   ON hubs (home_id);
CREATE INDEX nodes_home_id_idx  ON nodes (home_id);
CREATE INDEX alerts_home_id_idx ON alerts (home_id);

-- +goose Down
ALTER TABLE alerts         DROP COLUMN home_id;
ALTER TABLE power_outages  DROP COLUMN home_id;
ALTER TABLE power_readings DROP COLUMN home_id;
ALTER TABLE network_checks DROP COLUMN home_id;
ALTER TABLE heartbeats     DROP COLUMN home_id;
ALTER TABLE nodes          DROP COLUMN home_id;
ALTER TABLE hubs           DROP COLUMN home_id;
DROP TABLE homes;
DROP TABLE home_groups;
