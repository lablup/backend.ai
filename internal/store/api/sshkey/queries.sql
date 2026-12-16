-- name: CreateSSHKey :one
INSERT INTO ssh_keypairs (user_id, public_key, is_default)
VALUES (
    @user_id,
    @public_key,
    NOT EXISTS (SELECT 1 FROM ssh_keypairs k WHERE k.user_id = @user_id AND k.is_default)
)
RETURNING id, user_id, public_key, is_default, created_at, updated_at;

-- name: GetSSHKey :one
SELECT id, user_id, public_key, is_default, created_at, updated_at
FROM ssh_keypairs
WHERE id = @id;

-- name: ListSSHKeys :many
SELECT id, user_id, public_key, is_default, created_at, updated_at
FROM ssh_keypairs
WHERE id = ANY(@ids::uuid[]);

-- name: ListSSHKeyOwners :many
SELECT id, user_id
FROM ssh_keypairs
WHERE id = ANY(@ids::uuid[]);

-- name: LockSSHKey :one
SELECT id, user_id, public_key, is_default, created_at, updated_at
FROM ssh_keypairs
WHERE id = @id
FOR UPDATE;

-- name: ClearDefaultSSHKey :execrows
UPDATE ssh_keypairs
SET is_default = false, updated_at = now()
WHERE user_id = @user_id AND is_default AND id <> @id;

-- name: SetDefaultSSHKey :one
UPDATE ssh_keypairs
SET is_default = true, updated_at = CASE WHEN is_default THEN updated_at ELSE now() END
WHERE id = @id
RETURNING id, user_id, public_key, is_default, created_at, updated_at;

-- name: PurgeSSHKey :execrows
DELETE FROM ssh_keypairs
WHERE id = @id;

-- name: LockUserState :one
SELECT state
FROM users
WHERE id = @id
FOR SHARE;
