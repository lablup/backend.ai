-- name: GetEntityShare :one
SELECT id, sharer_user_id, recipient_entity_type, recipient_entity_id, recipient_email,
       target_entity_type, target_entity_id, permission_cap, expires_at, status, created_at, updated_at
FROM entity_shares
WHERE id = @id;

-- name: LockEntityShare :one
SELECT id, sharer_user_id, recipient_entity_type, recipient_entity_id, recipient_email,
       target_entity_type, target_entity_id, permission_cap, expires_at, status, created_at, updated_at
FROM entity_shares
WHERE id = @id
FOR UPDATE;

-- name: LockLiveShareOfRecipient :many
SELECT id, sharer_user_id, recipient_entity_type, recipient_entity_id, recipient_email,
       target_entity_type, target_entity_id, permission_cap, expires_at, status, created_at, updated_at
FROM entity_shares
WHERE recipient_entity_type = @recipient_type AND recipient_entity_id = @recipient_id
  AND target_entity_type = @target_type AND target_entity_id = @target_id
  AND status IN ('pending', 'accepted')
FOR UPDATE;

-- name: LockLiveShareOfEmail :many
SELECT id, sharer_user_id, recipient_entity_type, recipient_entity_id, recipient_email,
       target_entity_type, target_entity_id, permission_cap, expires_at, status, created_at, updated_at
FROM entity_shares
WHERE recipient_email = @recipient_email
  AND target_entity_type = @target_type AND target_entity_id = @target_id
  AND status IN ('pending', 'accepted')
FOR UPDATE;

-- name: InsertEntityShare :one
INSERT INTO entity_shares (id, sharer_user_id, recipient_entity_type, recipient_entity_id, recipient_email,
                           target_entity_type, target_entity_id, permission_cap, expires_at)
VALUES (@id, @sharer_user_id, @recipient_entity_type, @recipient_entity_id, @recipient_email,
        @target_entity_type, @target_entity_id, @permission_cap, @expires_at)
RETURNING id, sharer_user_id, recipient_entity_type, recipient_entity_id, recipient_email,
          target_entity_type, target_entity_id, permission_cap, expires_at, status, created_at, updated_at;

-- name: ReplaceEntityShareOffer :one
UPDATE entity_shares
SET sharer_user_id = @sharer_user_id, permission_cap = @permission_cap,
    expires_at = CASE WHEN status = 'accepted' THEN NULL ELSE @expires_at::timestamptz END, updated_at = now()
WHERE id = @id
RETURNING id, sharer_user_id, recipient_entity_type, recipient_entity_id, recipient_email,
          target_entity_type, target_entity_id, permission_cap, expires_at, status, created_at, updated_at;

-- name: SetEntityShareStatus :one
UPDATE entity_shares
SET status = @status::varchar, expires_at = CASE WHEN @status::varchar = 'accepted' THEN NULL ELSE expires_at END, updated_at = now()
WHERE id = @id
RETURNING id, sharer_user_id, recipient_entity_type, recipient_entity_id, recipient_email,
          target_entity_type, target_entity_id, permission_cap, expires_at, status, created_at, updated_at;

-- name: SelectProjectType :one
SELECT type FROM projects WHERE id = @id;

-- name: SelectPersonalProject :one
SELECT id FROM projects WHERE creator_id = @user_id AND type = 'personal';

-- name: SelectEntityNode :one
SELECT id FROM virtual_entities WHERE entity_type = @entity_type AND entity_id = @entity_id;

-- name: SelectOwnerOf :one
SELECT EXISTS (
    SELECT 1
    FROM entity_memberships em
    JOIN virtual_entities scope ON scope.id = em.virtual_entity_id
    JOIN virtual_entities member ON member.id = em.member_entity_id
    WHERE scope.entity_type = @scope_type AND scope.entity_id = @scope_id
      AND member.entity_type = @target_type AND member.entity_id = @target_id
      AND NOT em.capped
) AS owns;

-- name: SelectUserEmail :one
SELECT email FROM users WHERE id = @id;

-- name: LockOwnEdge :many
SELECT NOT em.capped AS owns
FROM entity_memberships em
JOIN virtual_entities scope ON scope.id = em.virtual_entity_id
JOIN virtual_entities member ON member.id = em.member_entity_id
WHERE scope.entity_type = @scope_type AND scope.entity_id = @scope_id
  AND member.entity_type = @target_type AND member.entity_id = @target_id
FOR UPDATE OF em;
