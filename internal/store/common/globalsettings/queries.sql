-- name: GetGlobalSettings :one
SELECT max_access_token_lifetime_days, updated_at
FROM global_settings
WHERE id;
