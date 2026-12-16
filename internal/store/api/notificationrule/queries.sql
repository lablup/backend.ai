-- name: CreateNotificationRule :one
INSERT INTO notification_rules (name, description, rule_type, channel_id, message_template, enabled, created_by)
VALUES (@name, sqlc.narg(description), @rule_type, @channel_id, @message_template, @enabled, sqlc.narg(created_by))
RETURNING id, name, description, rule_type, channel_id, message_template, enabled, created_by, created_at, updated_at, delivered_until;

-- name: GetNotificationRule :one
SELECT id, name, description, rule_type, channel_id, message_template, enabled, created_by, created_at, updated_at, delivered_until
FROM notification_rules
WHERE id = @id;

-- name: LockNotificationRule :one
SELECT id, name, description, rule_type, channel_id, message_template, enabled, created_by, created_at, updated_at, delivered_until
FROM notification_rules
WHERE id = @id
FOR UPDATE;

-- name: UpdateNotificationRule :one
-- A rule that is turned on again reads the changes after that time only: the read position of the
-- sender moves to now. A rule that is already on keeps its position.
UPDATE notification_rules
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    description = CASE WHEN @set_description::boolean THEN sqlc.narg(description)::text ELSE description END,
    message_template = COALESCE(sqlc.narg(message_template)::text, message_template),
    delivered_until = CASE WHEN COALESCE(sqlc.narg(enabled)::boolean AND NOT enabled, false) THEN now() ELSE delivered_until END,
    enabled = COALESCE(sqlc.narg(enabled)::boolean, enabled),
    updated_at = now()
WHERE id = @id
RETURNING id, name, description, rule_type, channel_id, message_template, enabled, created_by, created_at, updated_at, delivered_until;

-- name: ShareNotificationChannel :one
SELECT id
FROM notification_channels
WHERE id = @id
FOR SHARE;

-- name: PurgeNotificationRule :execrows
DELETE FROM notification_rules
WHERE id = @id;

-- name: GetNotificationChannelID :one
SELECT id
FROM notification_channels
WHERE id = @id;

-- name: GiveUpPendingDeliveries :execrows
-- Gives up the pending deliveries of a rule that is turned on again: what happened while it was
-- off is not sent.
UPDATE notification_deliveries
SET status = 'failed', next_attempt_at = NULL, error_message = @error_message, updated_at = now()
WHERE rule_id = @rule_id AND status = 'pending';
