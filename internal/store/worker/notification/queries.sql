-- name: ListCollectableRules :many
SELECT r.id, r.rule_type
FROM notification_rules r
WHERE r.enabled
ORDER BY r.id;

-- name: CollectDeliveries :execrows
-- Adds a delivery for each state change the rule picks from its read position on. A rule of a
-- disabled channel, of a disabled channel type or of a channel type no sender sends adds none.
INSERT INTO notification_deliveries (rule_id, history_id, history_created_at, target_type, target_id, next_attempt_at)
SELECT r.id, h.id, h.created_at, h.target_type, h.target_id, now()
FROM notification_rules r
JOIN notification_channels c ON c.id = r.channel_id AND c.enabled AND c.type = ANY(@channel_types::text[])
JOIN transition_history h ON h.created_at >= r.delivered_until AND h.created_at < now()
WHERE r.id = @rule_id AND r.enabled
    AND NOT EXISTS (SELECT 1 FROM entity_extensions e WHERE e.kind = @channel_kind::text AND e.name = c.type AND NOT e.enabled)
    AND h.target_type = @target_type::text AND h.category = 'state' AND (h.result = 'success' OR @include_failure::boolean)
    AND h.from_state IS DISTINCT FROM h.to_state
    AND (cardinality(@from_states::text[]) = 0 OR h.from_state = ANY(@from_states::text[]))
    AND (cardinality(@to_states::text[]) = 0 OR h.to_state = ANY(@to_states::text[]))
ON CONFLICT (rule_id, history_id) DO NOTHING;

-- name: AdvanceRule :exec
-- Moves the read position to just before now, so the next read covers the rows that committed
-- late. It never moves back.
UPDATE notification_rules
SET delivered_until = GREATEST(delivered_until, now() - make_interval(secs => @overlap_seconds::double precision))
WHERE id = @id;

-- name: ListDue :many
SELECT d.rule_id, d.history_id, d.history_created_at, d.target_id, d.attempts,
    r.rule_type, r.message_template,
    c.type AS channel_type, c.settings AS channel_settings, COALESCE(c.secret, '')::text AS channel_secret,
    COALESCE(h.from_state, '')::text AS from_state, COALESCE(h.to_state, '')::text AS to_state, COALESCE(h.result, '')::text AS result,
    COALESCE(s.name, '')::text AS session_name, COALESCE(s.session_type, '')::text AS session_type, COALESCE(s.cluster_mode, '')::text AS cluster_mode,
    COALESCE(dep.name, '')::text AS deployment_name, COALESCE(dom.name::text, '')::text AS domain_name,
    COALESCE(dep.project_id::text, '')::text AS project_id, COALESCE(rg.name, '')::text AS resource_group,
    COALESCE(ar.artifact_id::text, '')::text AS artifact_id, COALESCE(art.name, '')::text AS artifact_name,
    COALESCE(art.type, '')::text AS artifact_type, COALESCE(reg.type, '')::text AS registry_type,
    COALESCE(art.registry_id::text, '')::text AS registry_id, COALESCE(ar.version, '')::text AS artifact_version,
    COALESCE(ar.digest, '')::text AS artifact_digest, COALESCE(ar.verification_result::text, '')::text AS verification_result
FROM notification_deliveries d
JOIN notification_rules r ON r.id = d.rule_id
JOIN notification_channels c ON c.id = r.channel_id
LEFT JOIN transition_history h ON h.created_at = d.history_created_at AND h.id = d.history_id
LEFT JOIN sessions s ON d.target_type = 'session' AND s.id = d.target_id
LEFT JOIN deployments dep ON d.target_type = 'deployment' AND dep.id = d.target_id
LEFT JOIN domains dom ON dom.id = dep.domain_id
LEFT JOIN resource_groups rg ON rg.id = dep.resource_group_id
LEFT JOIN artifact_revisions ar ON d.target_type = 'artifact_revision' AND ar.id = d.target_id
LEFT JOIN artifacts art ON art.id = ar.artifact_id
LEFT JOIN artifact_registries reg ON reg.id = art.registry_id
WHERE d.status = 'pending' AND d.next_attempt_at <= now()
    AND r.enabled AND c.enabled
    AND NOT EXISTS (SELECT 1 FROM entity_extensions e WHERE e.kind = @channel_kind::text AND e.name = c.type AND NOT e.enabled)
ORDER BY d.next_attempt_at, d.rule_id, d.history_id
LIMIT @lim;

-- name: MarkSucceeded :execrows
UPDATE notification_deliveries
SET status = 'succeeded', attempts = attempts + 1, next_attempt_at = NULL, error_message = NULL, updated_at = now()
WHERE rule_id = @rule_id AND history_id = @history_id AND status = 'pending';

-- name: MarkRetry :execrows
UPDATE notification_deliveries
SET attempts = attempts + 1, next_attempt_at = @next_attempt_at, error_message = @error_message, updated_at = now()
WHERE rule_id = @rule_id AND history_id = @history_id AND status = 'pending';

-- name: MarkFailed :execrows
UPDATE notification_deliveries
SET status = 'failed', attempts = attempts + 1, next_attempt_at = NULL, error_message = @error_message, updated_at = now()
WHERE rule_id = @rule_id AND history_id = @history_id AND status = 'pending';
