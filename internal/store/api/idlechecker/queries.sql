-- name: CreateIdleChecker :one
INSERT INTO idle_checkers (
    name, description, type, settings, metric_preset_id, target_session_types, initial_grace_period_seconds
)
VALUES (
    @name, sqlc.narg(description), @type, @settings::jsonb, sqlc.narg(metric_preset_id),
    @target_session_types::varchar[], @initial_grace_period_seconds::integer
)
RETURNING id, name, description, type, settings, metric_preset_id, target_session_types,
    initial_grace_period_seconds, created_at, updated_at;

-- name: GetIdleChecker :one
SELECT id, name, description, type, settings, metric_preset_id, target_session_types,
    initial_grace_period_seconds, created_at, updated_at
FROM idle_checkers
WHERE id = @id;

-- name: LockIdleChecker :one
SELECT id, name, description, type, settings, metric_preset_id, target_session_types,
    initial_grace_period_seconds, created_at, updated_at
FROM idle_checkers
WHERE id = @id
FOR UPDATE;

-- name: UpdateIdleChecker :one
UPDATE idle_checkers
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    description = CASE
        WHEN @clear_description::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(description)::text, description)
    END,
    type = COALESCE(sqlc.narg(type)::varchar, type),
    settings = COALESCE(sqlc.narg(settings)::jsonb, settings),
    metric_preset_id = CASE
        WHEN @clear_metric_preset::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(metric_preset_id)::uuid, metric_preset_id)
    END,
    target_session_types = COALESCE(sqlc.narg(target_session_types)::varchar[], target_session_types),
    initial_grace_period_seconds = COALESCE(sqlc.narg(initial_grace_period_seconds)::integer, initial_grace_period_seconds),
    updated_at = now()
WHERE id = @id
RETURNING id, name, description, type, settings, metric_preset_id, target_session_types,
    initial_grace_period_seconds, created_at, updated_at;

-- name: PurgeIdleChecker :execrows
DELETE FROM idle_checkers
WHERE id = @id;

-- name: GetPresetLabels :one
SELECT target_type, filter_labels, group_labels
FROM metric_presets
WHERE id = @id;

-- name: IdleCheckerExists :one
SELECT EXISTS (SELECT 1 FROM idle_checkers WHERE id = @id);

-- name: ScopeNodeExists :one
SELECT EXISTS (SELECT 1 FROM virtual_entities WHERE entity_type = @scope_type AND entity_id = @scope_id);

-- name: InsertIdleCheckerBinding :execrows
INSERT INTO idle_checker_bindings (idle_checker_id, scope_type, scope_id, enabled)
VALUES (@idle_checker_id, @scope_type, @scope_id, @enabled)
ON CONFLICT DO NOTHING;

-- name: DeleteIdleCheckerBinding :execrows
DELETE FROM idle_checker_bindings
WHERE idle_checker_id = @idle_checker_id AND scope_type = @scope_type AND scope_id = @scope_id;

-- name: GetIdleCheckerBinding :one
SELECT idle_checker_id, scope_type, scope_id, enabled, created_at, updated_at
FROM idle_checker_bindings
WHERE idle_checker_id = @idle_checker_id AND scope_type = @scope_type AND scope_id = @scope_id;

-- name: SetIdleCheckerBindingEnabled :one
UPDATE idle_checker_bindings
SET enabled = @enabled,
    updated_at = CASE WHEN enabled = @enabled THEN updated_at ELSE now() END
WHERE idle_checker_id = @idle_checker_id AND scope_type = @scope_type AND scope_id = @scope_id
RETURNING idle_checker_id, scope_type, scope_id, enabled, created_at, updated_at;

-- name: SessionExists :one
SELECT EXISTS (SELECT 1 FROM sessions WHERE id = @id);

-- name: ExcludeSessionIdleCheck :one
INSERT INTO session_idle_checks (session_id, idle_checker_id, expire_at, last_status, last_message, is_manual, manually_triggered_by)
VALUES (@session_id, @idle_checker_id, NULL, 'excluded', 'Excluded from idle checks.', true, @user_id)
ON CONFLICT (session_id, idle_checker_id) DO UPDATE
SET expire_at = NULL,
    last_status = 'excluded',
    last_message = 'Excluded from idle checks.',
    is_manual = true,
    manually_triggered_by = @user_id,
    updated_at = now()
RETURNING session_id, idle_checker_id, last_status, last_message, expire_at, is_manual, manually_triggered_by, updated_at;

-- name: IncludeSessionIdleCheck :one
INSERT INTO session_idle_checks (session_id, idle_checker_id, expire_at, last_status, last_message, is_manual, manually_triggered_by)
VALUES (@session_id, @idle_checker_id, NULL, 'not_checked', 'Not checked yet.', true, @user_id)
ON CONFLICT (session_id, idle_checker_id) DO UPDATE
SET expire_at = NULL,
    last_status = 'not_checked',
    last_message = 'Not checked yet.',
    is_manual = true,
    manually_triggered_by = @user_id,
    updated_at = now()
RETURNING session_id, idle_checker_id, last_status, last_message, expire_at, is_manual, manually_triggered_by, updated_at;
