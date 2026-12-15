-- name: CreateErrorLog :one
INSERT INTO error_logs (user_id, severity, source, message, context_lang, context_env, request_url, request_status, traceback)
VALUES (@user_id, @severity, @source, @message, @context_lang, @context_env::jsonb, sqlc.narg(request_url), sqlc.narg(request_status), sqlc.narg(traceback))
RETURNING id, user_id, severity, source, message, context_lang, context_env, request_url, request_status, traceback, is_cleared, created_at;

-- name: ListErrorLogsByID :many
SELECT id, user_id, severity, source, message, context_lang, context_env, request_url, request_status, traceback, is_cleared, created_at
FROM error_logs
WHERE id = ANY(@ids::uuid[]);
