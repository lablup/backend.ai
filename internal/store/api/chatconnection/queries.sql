-- name: CreateChatConnection :one
INSERT INTO chat_connections (id, user_id, name, base_url, api_key, model)
VALUES (@id, @user_id, @name, @base_url, sqlc.narg(api_key), sqlc.narg(model))
RETURNING id, user_id, name, base_url, model, created_at, updated_at, (api_key IS NOT NULL)::boolean AS has_api_key;

-- name: GetChatConnection :one
SELECT id, user_id, name, base_url, model, created_at, updated_at, (api_key IS NOT NULL)::boolean AS has_api_key
FROM chat_connections
WHERE id = @id;

-- name: ListChatConnectionsOfUser :many
SELECT id, user_id, name, base_url, model, created_at, updated_at, (api_key IS NOT NULL)::boolean AS has_api_key
FROM chat_connections
WHERE id = ANY(@ids::uuid[]) AND user_id = @user_id;

-- name: ListChatConnectionsWithKey :many
SELECT id
FROM chat_connections
WHERE id = ANY(@ids::uuid[]) AND api_key IS NOT NULL;

-- name: LockUserState :one
SELECT state
FROM users
WHERE id = @id
FOR SHARE;

-- name: GetChatConnectionAPIKey :one
SELECT api_key
FROM chat_connections
WHERE id = @id AND user_id = @user_id;

-- name: LockChatConnection :one
SELECT id, user_id, name, base_url, model, created_at, updated_at, (api_key IS NOT NULL)::boolean AS has_api_key
FROM chat_connections
WHERE id = @id AND user_id = @user_id
FOR UPDATE;

-- name: UpdateChatConnection :one
UPDATE chat_connections
SET name = @name,
    base_url = @base_url,
    model = sqlc.narg(model),
    api_key = CASE WHEN @set_api_key::boolean THEN sqlc.narg(api_key) ELSE api_key END,
    updated_at = now()
WHERE id = @id AND user_id = @user_id
RETURNING id, user_id, name, base_url, model, created_at, updated_at, (api_key IS NOT NULL)::boolean AS has_api_key;

-- name: PurgeChatConnection :one
DELETE FROM chat_connections
WHERE id = @id AND user_id = @user_id
RETURNING id, user_id, name, base_url, model, created_at, updated_at, (api_key IS NOT NULL)::boolean AS has_api_key;
