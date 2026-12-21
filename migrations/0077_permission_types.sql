-- BEP-1102: the permission types are the entity kinds, the dangling fields (READ only) and the
-- two metric types. This file deletes the permission rows of the pairs that left the matrix, in
-- the roles and in the role presets: a field with an owner (`error_log`, `entity_label`,
-- `kernel_group`) and `entity_extension` have no permission type, and `audit_log` and
-- `transition_history` keep READ.

-- +goose Up

DELETE FROM public.permissions
WHERE entity_type IN ('error_log', 'entity_label', 'kernel_group', 'entity_extension')
   OR (entity_type IN ('audit_log', 'transition_history') AND permission <> 1);

DELETE FROM public.role_permission_presets
WHERE entity_type IN ('error_log', 'entity_label', 'kernel_group', 'entity_extension')
   OR (entity_type IN ('audit_log', 'transition_history') AND permission <> 1);
