-- name: CreateNotificationChannel :one
INSERT INTO notification_channels (name, description, type, settings, secret, enabled, created_by)
VALUES (@name, sqlc.narg(description), @type, @settings::jsonb, sqlc.narg(secret), @enabled, sqlc.narg(created_by))
RETURNING id, name, description, type, enabled, created_by, created_at, updated_at, settings, secret;

-- name: GetNotificationChannel :one
SELECT id, name, description, type, enabled, created_by, created_at, updated_at, settings, secret
FROM notification_channels
WHERE id = @id;

-- name: LockNotificationChannel :one
SELECT id, name, description, type, enabled, created_by, created_at, updated_at, settings, secret
FROM notification_channels
WHERE id = @id
FOR UPDATE;

-- name: UpdateNotificationChannel :one
UPDATE notification_channels
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    description = CASE WHEN @set_description::boolean THEN sqlc.narg(description)::text ELSE description END,
    settings = COALESCE(sqlc.narg(settings)::jsonb, settings),
    secret = CASE WHEN @set_secret::boolean THEN sqlc.narg(secret)::text ELSE secret END,
    enabled = COALESCE(sqlc.narg(enabled)::boolean, enabled),
    updated_at = now()
WHERE id = @id
RETURNING id, name, description, type, enabled, created_by, created_at, updated_at, settings, secret;

-- name: ListNotificationChannelSecrets :many
SELECT id, secret
FROM notification_channels
WHERE id = ANY(@ids::uuid[]);

-- name: NotificationChannelHasRules :one
SELECT EXISTS (SELECT 1 FROM notification_rules WHERE channel_id = @id)::boolean;

-- name: PurgeNotificationChannel :execrows
DELETE FROM notification_channels
WHERE id = @id;

-- name: GiveUpPendingDeliveriesOfChannel :execrows
-- Gives up the pending deliveries of the rules of a channel that is turned on again.
UPDATE notification_deliveries
SET status = 'failed', next_attempt_at = NULL, error_message = @error_message, updated_at = now()
WHERE status = 'pending' AND rule_id IN (SELECT id FROM notification_rules WHERE channel_id = @channel_id);
