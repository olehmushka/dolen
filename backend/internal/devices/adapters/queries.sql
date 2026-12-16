-- name: InsertHubIfMissing :exec
INSERT INTO hubs (id, first_seen_at, last_seen_at)
VALUES (@id, @seen_at, @seen_at)
ON CONFLICT (id) DO NOTHING;

-- name: LockHub :one
SELECT id, first_seen_at, last_seen_at FROM hubs WHERE id = @id FOR UPDATE;

-- name: GetHub :one
SELECT id, first_seen_at, last_seen_at FROM hubs WHERE id = @id;

-- name: UpdateHubLastSeen :exec
UPDATE hubs SET last_seen_at = @last_seen_at WHERE id = @id;

-- name: ListHubs :many
SELECT id, first_seen_at, last_seen_at FROM hubs ORDER BY id;

-- name: ListNodesByHub :many
SELECT hub_id, id, first_seen_at, last_seen_at FROM nodes WHERE hub_id = @hub_id ORDER BY id;

-- name: ListNodes :many
SELECT hub_id, id, first_seen_at, last_seen_at FROM nodes ORDER BY hub_id, id;

-- name: UpsertNode :exec
INSERT INTO nodes (hub_id, id, first_seen_at, last_seen_at)
VALUES (@hub_id, @id, @first_seen_at, @last_seen_at)
ON CONFLICT (hub_id, id) DO UPDATE SET last_seen_at = EXCLUDED.last_seen_at;
