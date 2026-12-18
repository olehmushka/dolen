-- name: OpenAlert :execrows
INSERT INTO alerts (home_id, kind, hub_id, node_id, cause, opened_at)
VALUES (@home_id, @kind, @hub_id, @node_id, @cause, @opened_at)
ON CONFLICT (kind, hub_id, node_id) WHERE resolved_at IS NULL DO NOTHING;

-- name: ResolveAlert :execrows
UPDATE alerts
SET resolved_at = GREATEST(sqlc.arg(resolved_at)::timestamptz, opened_at)
WHERE kind = @kind AND hub_id = @hub_id AND node_id = @node_id AND resolved_at IS NULL;

-- name: ListOpenAlerts :many
SELECT id, kind, hub_id, node_id, cause, opened_at, resolved_at, home_id
FROM alerts
WHERE resolved_at IS NULL
ORDER BY opened_at, id
LIMIT @lim;

-- name: ListResolvedAlerts :many
SELECT id, kind, hub_id, node_id, cause, opened_at, resolved_at, home_id
FROM alerts
WHERE resolved_at IS NOT NULL
ORDER BY resolved_at DESC, id DESC
LIMIT @lim;
