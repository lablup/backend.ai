-- name: UpdateGlobalSettings :one
UPDATE global_settings
SET max_access_token_lifetime_days = COALESCE(sqlc.narg(max_access_token_lifetime_days)::integer, max_access_token_lifetime_days),
    updated_at = now()
WHERE id
RETURNING max_access_token_lifetime_days, updated_at;
