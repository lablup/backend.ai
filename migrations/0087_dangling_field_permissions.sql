-- BEP-1102: a dangling field (`audit_log`, `transition_history`) and the metrics of a session or an
-- agent (`session_metric`, `agent_metric`) have no permission type: the READ of the entity decides.
-- This file deletes their permission rows, in the roles and in the role presets. A role left with
-- no permission stays.

-- +goose Up

-- A role and a preset that lose a row get a new `updated_at`, as every change of the permission
-- list does.
WITH removed AS (
    DELETE FROM public.permissions
    WHERE entity_type IN ('audit_log', 'transition_history', 'session_metric', 'agent_metric')
    RETURNING role_id
)
UPDATE public.roles SET updated_at = now() WHERE id IN (SELECT role_id FROM removed);

WITH removed AS (
    DELETE FROM public.role_permission_presets
    WHERE entity_type IN ('audit_log', 'transition_history', 'session_metric', 'agent_metric')
    RETURNING role_preset_id
)
UPDATE public.role_presets SET updated_at = now() WHERE id IN (SELECT role_preset_id FROM removed);
