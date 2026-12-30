-- name: ListGatewayAuthTargets :many
-- The authenticated ingress gateways that are a Gateway, each with what is saved of its Gateway.
SELECT i.id AS ingress_gateway_id, i.execution_environment_id,
    COALESCE(i.gateway_namespace, '')::text AS gateway_namespace, COALESCE(i.gateway_name, '')::text AS gateway_name,
    (r.gateway_name IS NOT NULL)::boolean AS recorded,
    r.ingress_gateway_id AS record_ingress_gateway_id, r.token_hash,
    COALESCE(r.state, '')::text AS state, COALESCE(r.failure_reason, '')::text AS failure_reason,
    (t.ingress_gateway_id IS NOT NULL)::boolean AS token_valid,
    COALESCE(t.created_at <= now() - @rotate_after::interval, false)::boolean AS rotation_due
FROM ingress_gateways i
JOIN ingress_gateway_groups g ON g.id = i.ingress_gateway_group_id
LEFT JOIN ingress_gateway_auths r ON r.execution_environment_id = i.execution_environment_id
    AND r.gateway_namespace = i.gateway_namespace AND r.gateway_name = i.gateway_name
LEFT JOIN ingress_component_tokens t ON r.ingress_gateway_id = i.id AND t.ingress_gateway_id = r.ingress_gateway_id AND t.token_hash = r.token_hash
WHERE i.kind = 'kubernetes' AND g.purpose = 'authenticated'
ORDER BY i.id;

-- name: LockGatewayAuthIngressGateway :execrows
-- Locks the ingress gateway while it is an authenticated one of the Gateway, so that it keeps the Gateway
-- until the commit.
SELECT i.id
FROM ingress_gateways i
JOIN ingress_gateway_groups g ON g.id = i.ingress_gateway_group_id
WHERE i.id = @id AND i.execution_environment_id = @execution_environment_id
    AND i.gateway_namespace = @gateway_namespace::text AND i.gateway_name = @gateway_name::text
    AND i.kind = 'kubernetes' AND g.purpose = 'authenticated'
FOR SHARE OF i;

-- name: AddComponentToken :exec
INSERT INTO ingress_component_tokens (ingress_gateway_id, token_hash)
VALUES (@ingress_gateway_id, @token_hash);

-- name: SetGatewayAuthToken :exec
INSERT INTO ingress_gateway_auths (execution_environment_id, gateway_namespace, gateway_name, ingress_gateway_id, token_hash)
VALUES (@execution_environment_id, @gateway_namespace, @gateway_name, @ingress_gateway_id::uuid, @token_hash)
ON CONFLICT (execution_environment_id, gateway_namespace, gateway_name) DO UPDATE
SET ingress_gateway_id = EXCLUDED.ingress_gateway_id, token_hash = EXCLUDED.token_hash, state = 'pending',
    failure_reason = NULL, unused_since = NULL, changed_at = now(), updated_at = now();

-- name: TakeGatewayAuth :exec
-- Makes the record of the Gateway one of the ingress gateway, with no token. A record of the ingress gateway is
-- left as it is.
INSERT INTO ingress_gateway_auths AS r (execution_environment_id, gateway_namespace, gateway_name, ingress_gateway_id)
VALUES (@execution_environment_id, @gateway_namespace, @gateway_name, @ingress_gateway_id::uuid)
ON CONFLICT (execution_environment_id, gateway_namespace, gateway_name) DO UPDATE
SET ingress_gateway_id = EXCLUDED.ingress_gateway_id, token_hash = NULL, state = 'pending',
    failure_reason = NULL, unused_since = NULL, changed_at = now(), updated_at = now()
WHERE r.ingress_gateway_id IS DISTINCT FROM EXCLUDED.ingress_gateway_id;

-- name: SetGatewayAuthState :exec
-- Applied needs a token the api takes. changed_at moves with the state alone, and a row that
-- says the same already is not written.
UPDATE ingress_gateway_auths r
SET state = @state::text, failure_reason = NULLIF(@failure_reason::text, ''), unused_since = NULL,
    changed_at = CASE WHEN r.state = @state::text THEN r.changed_at ELSE now() END, updated_at = now()
WHERE r.execution_environment_id = @execution_environment_id AND r.gateway_namespace = @gateway_namespace
    AND r.gateway_name = @gateway_name AND r.ingress_gateway_id = @ingress_gateway_id::uuid
    AND r.token_hash IS NOT DISTINCT FROM sqlc.narg(token_hash)::bytea
    AND (@state::text <> 'applied' OR EXISTS (
        SELECT 1 FROM ingress_component_tokens t WHERE t.ingress_gateway_id = r.ingress_gateway_id AND t.token_hash = r.token_hash))
    AND (r.state <> @state::text OR r.failure_reason IS DISTINCT FROM NULLIF(@failure_reason::text, '')
        OR r.unused_since IS NOT NULL);

-- name: HasGatewayAuthState :one
-- Whether the row has the state, under the conditions SetGatewayAuthState writes it.
SELECT EXISTS (
    SELECT 1 FROM ingress_gateway_auths r
    WHERE r.execution_environment_id = @execution_environment_id AND r.gateway_namespace = @gateway_namespace
        AND r.gateway_name = @gateway_name AND r.ingress_gateway_id = @ingress_gateway_id::uuid
        AND r.token_hash IS NOT DISTINCT FROM sqlc.narg(token_hash)::bytea
        AND r.state = @state::text AND r.failure_reason IS NOT DISTINCT FROM NULLIF(@failure_reason::text, '')
        AND r.unused_since IS NULL
        AND (@state::text <> 'applied' OR EXISTS (
            SELECT 1 FROM ingress_component_tokens t WHERE t.ingress_gateway_id = r.ingress_gateway_id AND t.token_hash = r.token_hash))
)::boolean AS held;

-- name: MarkUnusedGatewayAuths :execrows
-- A record of a Gateway no authenticated ingress gateway uses is not applied from now on.
UPDATE ingress_gateway_auths r
SET unused_since = now(), state = 'pending', failure_reason = NULL,
    changed_at = CASE WHEN r.state = 'pending' THEN r.changed_at ELSE now() END, updated_at = now()
WHERE r.unused_since IS NULL AND NOT EXISTS (
    SELECT 1 FROM ingress_gateways i
    JOIN ingress_gateway_groups g ON g.id = i.ingress_gateway_group_id
    WHERE i.execution_environment_id = r.execution_environment_id AND i.gateway_namespace = r.gateway_namespace
        AND i.gateway_name = r.gateway_name AND i.kind = 'kubernetes' AND g.purpose = 'authenticated');

-- name: ListUnusedGatewayAuths :many
SELECT execution_environment_id, gateway_namespace, gateway_name, ingress_gateway_id, token_hash, state,
    COALESCE(failure_reason, '')::text AS failure_reason
FROM ingress_gateway_auths
WHERE unused_since <= now() - @unused_for::interval
ORDER BY execution_environment_id, gateway_namespace, gateway_name;

-- name: SetUnusedGatewayAuthReason :exec
UPDATE ingress_gateway_auths
SET failure_reason = NULLIF(@failure_reason::text, ''), updated_at = now()
WHERE execution_environment_id = @execution_environment_id AND gateway_namespace = @gateway_namespace
    AND gateway_name = @gateway_name AND unused_since IS NOT NULL
    AND failure_reason IS DISTINCT FROM NULLIF(@failure_reason::text, '');

-- name: DeleteUnusedGatewayAuth :exec
DELETE FROM ingress_gateway_auths r
WHERE r.execution_environment_id = @execution_environment_id AND r.gateway_namespace = @gateway_namespace
    AND r.gateway_name = @gateway_name AND r.unused_since IS NOT NULL;

-- name: DeleteOldComponentTokens :execrows
-- The tokens of an ingress gateway other than the one its Gateway has had applied for applied_for. None
-- is deleted while the ingress gateway has a record of another Gateway, or while another Gateway of the
-- execution environment has not been applied for applied_for: either may still send one.
DELETE FROM ingress_component_tokens t
USING ingress_gateways i, ingress_gateway_auths r
WHERE i.id = t.ingress_gateway_id AND r.execution_environment_id = i.execution_environment_id
    AND r.gateway_namespace = i.gateway_namespace AND r.gateway_name = i.gateway_name
    AND r.ingress_gateway_id = i.id AND r.state = 'applied' AND r.changed_at <= now() - @applied_for::interval
    AND t.token_hash <> r.token_hash
    AND NOT EXISTS (
        SELECT 1 FROM ingress_gateway_auths o
        WHERE o.ingress_gateway_id = i.id
            AND (o.execution_environment_id, o.gateway_namespace, o.gateway_name)
                <> (r.execution_environment_id, r.gateway_namespace, r.gateway_name))
    AND NOT EXISTS (
        SELECT 1 FROM ingress_gateway_auths p
        WHERE p.execution_environment_id = r.execution_environment_id
            AND (p.state <> 'applied' OR p.changed_at > now() - @applied_for::interval)
            AND (p.gateway_namespace, p.gateway_name) <> (r.gateway_namespace, r.gateway_name));

-- name: ListPublicFrontends :many
-- The frontends of the public group whose ingress gateway is the Gateway. One whose previous
-- address is of authenticated use is left out: its route may keep that address open until the
-- current one is applied.
SELECT f.id
FROM ingress_gateways i
JOIN ingress_gateway_groups g ON g.id = i.ingress_gateway_group_id
JOIN ingress_frontends f ON f.ingress_gateway_group_id = i.ingress_gateway_group_id
WHERE i.execution_environment_id = @execution_environment_id AND i.gateway_namespace = @gateway_namespace::text
    AND i.gateway_name = @gateway_name::text AND i.kind = 'kubernetes' AND g.purpose = 'public'
    AND NOT EXISTS (
        SELECT 1 FROM ingress_gateway_groups pg
        WHERE pg.id = f.previous_ingress_gateway_group_id AND pg.purpose = 'authenticated')
ORDER BY f.id;

-- name: IsGatewayAuthDeletable :one
-- Whether the Gateway is still unused.
SELECT EXISTS (
    SELECT 1 FROM ingress_gateway_auths r
    WHERE r.execution_environment_id = @execution_environment_id AND r.gateway_namespace = @gateway_namespace
        AND r.gateway_name = @gateway_name AND r.unused_since IS NOT NULL
        AND NOT EXISTS (
            SELECT 1 FROM ingress_gateways i
            JOIN ingress_gateway_groups g ON g.id = i.ingress_gateway_group_id
            WHERE i.execution_environment_id = r.execution_environment_id AND i.gateway_namespace = r.gateway_namespace
                AND i.gateway_name = r.gateway_name AND i.kind = 'kubernetes' AND g.purpose = 'authenticated')
)::boolean AS deletable;
