-- name: LockGroups :exec
-- Serialises changes to the group tree: a check and its write see one tree.
LOCK TABLE home_groups IN SHARE ROW EXCLUSIVE MODE;

-- name: GroupChain :many
-- The group, then its ancestors up to the root. The depth bound stops the
-- walk even on a corrupt tree.
WITH RECURSIVE chain (id, parent_id, depth) AS (
    SELECT g.id, g.parent_id, 1 FROM home_groups g WHERE g.id = @id
    UNION ALL
    SELECT g.id, g.parent_id, c.depth + 1
    FROM home_groups g JOIN chain c ON g.id = c.parent_id
    WHERE c.depth < 64
)
SELECT chain.id FROM chain ORDER BY chain.depth;

-- name: SubtreeHeight :one
-- Levels of the group and its descendants; 0 when the group does not exist.
WITH RECURSIVE sub (id, depth) AS (
    SELECT g.id, 1 FROM home_groups g WHERE g.id = @id
    UNION ALL
    SELECT g.id, s.depth + 1
    FROM home_groups g JOIN sub s ON g.parent_id = s.id
    WHERE s.depth < 64
)
SELECT COALESCE(MAX(sub.depth), 0)::int AS height FROM sub;

-- name: InsertGroup :one
INSERT INTO home_groups (parent_id) VALUES (sqlc.narg(parent_id)) RETURNING id;

-- name: SetGroupParent :execrows
UPDATE home_groups SET parent_id = sqlc.narg(parent_id) WHERE id = @id;

-- name: InsertHome :one
INSERT INTO homes (group_id) VALUES (sqlc.narg(group_id)) RETURNING id;

-- name: ListHomes :many
SELECT id, group_id FROM homes ORDER BY id;
