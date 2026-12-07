-- name: CurrentWriteLSN :one
SELECT pg_current_wal_lsn()::text AS lsn;

-- name: UpsertUserWritePosition :execrows
INSERT INTO user_write_positions (user_id, lsn)
VALUES (@user_id, (@lsn::text)::pg_lsn)
ON CONFLICT (user_id) DO UPDATE
SET lsn = EXCLUDED.lsn, updated_at = now()
WHERE user_write_positions.lsn < EXCLUDED.lsn;

-- name: UpdatePermissionWritePosition :execrows
UPDATE permission_write_position
SET lsn = (@lsn::text)::pg_lsn, updated_at = now()
WHERE id AND lsn < (@lsn::text)::pg_lsn;

-- name: GetWritePositions :one
SELECT
    p.lsn::text AS permission_lsn,
    COALESCE(u.lsn, '0/0'::pg_lsn)::text AS user_lsn
FROM permission_write_position p
LEFT JOIN user_write_positions u ON u.user_id = @user_id
WHERE p.id;
