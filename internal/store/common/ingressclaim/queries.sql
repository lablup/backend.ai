-- name: GetSessionTargetScopes :one
-- The user of a session whose user is purged is the nil id.
SELECT p.domain_id::uuid AS domain_id, p.id::uuid AS project_id,
       COALESCE(s.user_id, '00000000-0000-0000-0000-000000000000')::uuid AS user_id
FROM sessions s
JOIN projects p ON p.id = s.project_id
WHERE s.id = @id::uuid;

-- name: GetDeploymentTargetScopes :one
SELECT domain_id::uuid AS domain_id, project_id::uuid AS project_id, owner_id::uuid AS user_id
FROM deployments
WHERE id = @id::uuid;

-- name: LockClaimGroup :one
-- The share lock makes an update of the pool or the client networks of the group wait for the
-- claim to commit, and the claim wait for the update.
SELECT https_ports, tcp_ports, (cardinality(allowed_client_ips) > 0)::boolean AS restricts_clients
FROM ingress_gateway_groups
WHERE id = @id::uuid
FOR SHARE;

-- name: CountClaimGroupHolders :one
SELECT count(*)
FROM entity_ingress_gateway_group_relations
WHERE ingress_gateway_group_id = @ingress_gateway_group_id::uuid
  AND ((entity_type = 'domain' AND entity_id = @domain_id::uuid)
    OR (entity_type = 'project' AND entity_id = @project_id::uuid));

-- name: LockClaimTargetBackend :one
SELECT id::uuid AS id
FROM ingress_backends
WHERE entity_type = @entity_type AND entity_id = @entity_id::uuid
  AND app_name IS NOT DISTINCT FROM sqlc.narg(app_name)::text
  AND port IS NOT DISTINCT FROM sqlc.narg(port)::integer
FOR NO KEY UPDATE;

-- name: LockClaimIngressBackend :one
SELECT id::uuid AS id
FROM ingress_backends
WHERE ingress_id = @ingress_id::uuid
  AND entity_type = @entity_type AND entity_id = @entity_id::uuid
  AND app_name IS NOT DISTINCT FROM sqlc.narg(app_name)::text
  AND port IS NOT DISTINCT FROM sqlc.narg(port)::integer
FOR NO KEY UPDATE;

-- name: InsertClaimIngress :one
INSERT INTO ingresses (entity_type, entity_id)
VALUES (@entity_type, @entity_id::uuid)
RETURNING id::uuid AS id;

-- name: UpsertClaimBackend :one
-- The update of nothing returns the backend that is there, with its ingress, and locks it.
INSERT INTO ingress_backends (entity_type, entity_id, app_name, port, ingress_id)
VALUES (@entity_type, @entity_id::uuid, sqlc.narg(app_name), sqlc.narg(port), @ingress_id::uuid)
ON CONFLICT (entity_type, entity_id, app_name, port) DO UPDATE SET entity_type = excluded.entity_type
RETURNING id::uuid AS id, ingress_id::uuid AS ingress_id;

-- name: ListClaimTargetIngresses :many
-- The ingresses of the targets, locked in the order of their ids.
SELECT id::uuid AS id
FROM ingresses
WHERE entity_type = @entity_type AND entity_id = ANY(@entity_ids::uuid[])
ORDER BY id
FOR UPDATE;

-- name: DeleteClaimIngress :execrows
DELETE FROM ingresses
WHERE id = @id::uuid;

-- name: InsertClaimFrontend :one
-- A frontend with no name takes its id without `-`.
INSERT INTO ingress_frontends (id, ingress_id, ingress_gateway_group_id, subdomain, port)
SELECT n.id, b.ingress_id, @ingress_gateway_group_id::uuid,
       COALESCE(sqlc.narg(subdomain)::text, replace(n.id::text, '-', '')), @port::integer
FROM (SELECT uuid_generate_v7() AS id) AS n
JOIN ingress_backends b ON b.id = @ingress_backend_id::uuid
RETURNING id::uuid AS id, ingress_id::uuid AS ingress_id, subdomain;

-- name: DeleteClaimFrontend :exec
DELETE FROM ingress_frontends
WHERE id = @id::uuid;

-- name: InsertSubdomainClaim :execrows
INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id)
VALUES (@ingress_gateway_group_id::uuid, @subdomain, @ingress_frontend_id::uuid)
ON CONFLICT DO NOTHING;

-- name: InsertPortClaim :execrows
INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id)
VALUES (@ingress_gateway_group_id::uuid, @port, @ingress_frontend_id::uuid)
ON CONFLICT DO NOTHING;

-- name: NextFreePort :one
-- The lowest port of the pool above after that no frontend holds in the group. Port 443 is
-- shared and is not one of them.
SELECT p.port::integer AS port
FROM unnest(@pool::integer[]) AS p(port)
WHERE p.port > @after::integer
  AND p.port <> 443
  AND NOT EXISTS (
      SELECT 1 FROM ingress_frontend_ports c
      WHERE c.ingress_gateway_group_id = @ingress_gateway_group_id::uuid AND c.port = p.port AND c.port <> 443)
ORDER BY p.port
LIMIT 1;

-- name: SetClaimFrontendPort :exec
UPDATE ingress_frontends
SET port = @port
WHERE id = @id::uuid;

-- name: GetClaimFrontendBackend :one
SELECT b.id::uuid AS backend_id, b.entity_type, b.entity_id::uuid AS entity_id
FROM ingress_frontends f
JOIN ingress_backends b ON b.ingress_id = f.ingress_id
WHERE f.id = @id::uuid;

-- name: ListClaimBackendGroups :many
-- The current and previous groups of the frontends of the backend.
SELECT g.id::uuid AS id
FROM ingress_backends b
JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
CROSS JOIN LATERAL unnest(ARRAY[f.ingress_gateway_group_id, f.previous_ingress_gateway_group_id]) AS g(id)
WHERE b.id = @ingress_backend_id::uuid AND g.id IS NOT NULL;

-- name: ListClaimTargetGroups :many
SELECT g.id::uuid AS id
FROM ingress_backends b
JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
CROSS JOIN LATERAL unnest(ARRAY[f.ingress_gateway_group_id, f.previous_ingress_gateway_group_id]) AS g(id)
WHERE b.entity_type = @entity_type AND b.entity_id = @entity_id::uuid AND g.id IS NOT NULL;

-- name: LockClaimBackend :one
SELECT port
FROM ingress_backends
WHERE id = @id::uuid
FOR UPDATE;

-- name: LockClaimFrontends :many
SELECT f.id::uuid AS id, f.ingress_gateway_group_id::uuid AS ingress_gateway_group_id, f.subdomain, f.port, f.state
FROM ingress_frontends f
JOIN ingress_backends b ON b.ingress_id = f.ingress_id
WHERE b.id = @ingress_backend_id::uuid
ORDER BY f.id
FOR UPDATE OF f;

-- name: HasSubdomainClaim :one
SELECT EXISTS (
    SELECT 1 FROM ingress_frontend_subdomains
    WHERE ingress_gateway_group_id = @ingress_gateway_group_id::uuid AND subdomain = @subdomain
      AND ingress_frontend_id = @ingress_frontend_id::uuid) AS found;

-- name: HasPortClaim :one
SELECT EXISTS (
    SELECT 1 FROM ingress_frontend_ports
    WHERE ingress_gateway_group_id = @ingress_gateway_group_id::uuid AND port = @port
      AND ingress_frontend_id = @ingress_frontend_id::uuid) AS found;

-- name: MoveClaimFrontend :one
-- The previous address is the first one: it is set when there is none, kept by a later move and
-- cleared by a move back to it. The url stays, open until the worker writes the new one. Every
-- expression reads the row before the update.
UPDATE ingress_frontends
SET ingress_gateway_group_id = @ingress_gateway_group_id::uuid,
    subdomain = @subdomain::text,
    port = @port::integer,
    previous_ingress_gateway_group_id = CASE
        WHEN previous_ingress_gateway_group_id IS NULL THEN ingress_gateway_group_id
        WHEN previous_ingress_gateway_group_id = @ingress_gateway_group_id::uuid AND previous_subdomain = @subdomain::text AND previous_port = @port::integer THEN NULL
        ELSE previous_ingress_gateway_group_id END,
    previous_subdomain = CASE
        WHEN previous_ingress_gateway_group_id IS NULL THEN subdomain
        WHEN previous_ingress_gateway_group_id = @ingress_gateway_group_id::uuid AND previous_subdomain = @subdomain::text AND previous_port = @port::integer THEN NULL
        ELSE previous_subdomain END,
    previous_port = CASE
        WHEN previous_ingress_gateway_group_id IS NULL THEN port
        WHEN previous_ingress_gateway_group_id = @ingress_gateway_group_id::uuid AND previous_subdomain = @subdomain::text AND previous_port = @port::integer THEN NULL
        ELSE previous_port END,
    state = 'pending',
    failure_reason = NULL,
    changed_at = now(),
    updated_at = now()
WHERE id = @id::uuid
RETURNING ingress_id::uuid AS ingress_id;

-- name: ReleaseClaimFrontend :exec
UPDATE ingress_frontends
SET state = 'releasing',
    failure_reason = NULL,
    changed_at = now(),
    updated_at = now()
WHERE id = @id::uuid;

-- name: ClearClaimPrevious :many
-- No row for a frontend with no previous address.
UPDATE ingress_frontends
SET previous_ingress_gateway_group_id = NULL, previous_subdomain = NULL, previous_port = NULL, updated_at = now()
WHERE id = @id::uuid AND previous_ingress_gateway_group_id IS NOT NULL
RETURNING ingress_id::uuid AS ingress_id;

-- name: DeleteUnusedSubdomainClaims :exec
-- The names the frontend holds that are neither its current nor its previous one.
DELETE FROM ingress_frontend_subdomains c
WHERE c.ingress_frontend_id = @ingress_frontend_id::uuid
  AND NOT EXISTS (
      SELECT 1 FROM ingress_frontends f
      WHERE f.id = @ingress_frontend_id::uuid
        AND ((f.ingress_gateway_group_id = c.ingress_gateway_group_id AND f.subdomain = c.subdomain)
          OR (f.previous_ingress_gateway_group_id = c.ingress_gateway_group_id AND f.previous_subdomain = c.subdomain)));

-- name: DeleteUnusedPortClaims :exec
DELETE FROM ingress_frontend_ports c
WHERE c.ingress_frontend_id = @ingress_frontend_id::uuid
  AND NOT EXISTS (
      SELECT 1 FROM ingress_frontends f
      WHERE f.id = @ingress_frontend_id::uuid
        AND ((f.ingress_gateway_group_id = c.ingress_gateway_group_id AND f.port = c.port)
          OR (f.previous_ingress_gateway_group_id = c.ingress_gateway_group_id AND f.previous_port = c.port)));

-- name: SetClaimBackendPort :exec
UPDATE ingress_backends
SET port = sqlc.narg(port)
WHERE id = @id::uuid;

-- name: HasBareClaimBackend :one
-- Whether the deployment has a backend of the port with no frontend.
SELECT EXISTS (
    SELECT 1 FROM ingress_backends b
    WHERE b.entity_type = 'deployment' AND b.entity_id = @deployment_id::uuid
      AND b.port IS NOT DISTINCT FROM sqlc.narg(port)
      AND NOT EXISTS (SELECT 1 FROM ingress_frontends f WHERE f.ingress_id = b.ingress_id));

-- name: PendClaimBackendFrontends :exec
UPDATE ingress_frontends f
SET state = 'pending',
    failure_reason = NULL,
    changed_at = now(),
    updated_at = now()
FROM ingress_backends b
WHERE b.id = @ingress_backend_id::uuid AND f.ingress_id = b.ingress_id AND f.state <> 'releasing';

-- name: ListClaimTargetBackends :many
-- The backends of the ingresses of the target that are not wanted purged, and whether each has
-- a frontend that is not being released.
SELECT b.port,
       EXISTS (SELECT 1 FROM ingress_frontends f WHERE f.ingress_id = b.ingress_id AND f.state <> 'releasing')::boolean AS addressed
FROM ingress_backends b
JOIN ingresses i ON i.id = b.ingress_id
WHERE b.entity_type = @entity_type AND b.entity_id = @entity_id::uuid
  AND i.desired_state IS DISTINCT FROM 'purged'
ORDER BY b.port NULLS FIRST;

-- name: ListClaimTargetFrontends :many
-- The frontends of the target that are not being released, with their groups.
SELECT f.id::uuid AS id, f.ingress_gateway_group_id::uuid AS ingress_gateway_group_id
FROM ingress_backends b
JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
WHERE b.entity_type = @entity_type AND b.entity_id = @entity_id::uuid AND f.state <> 'releasing'
ORDER BY f.id;

-- name: PendClaimTargetFrontends :execrows
-- The frontends of the targets that are not being released. The rows are locked in the order of
-- their ids, as every write of several frontends locks them.
WITH locked AS MATERIALIZED (
    SELECT f.id
    FROM ingress_frontends f
    JOIN ingress_backends b ON b.ingress_id = f.ingress_id
    WHERE b.entity_type = @entity_type AND b.entity_id = ANY(@entity_ids::uuid[]) AND f.state <> 'releasing'
    ORDER BY f.id
    FOR NO KEY UPDATE OF f)
UPDATE ingress_frontends
SET state = 'pending',
    failure_reason = NULL,
    changed_at = now(),
    updated_at = now()
WHERE id IN (SELECT id FROM locked);

-- name: LockClaimSession :one
-- The share lock makes the move of the session to a finished state wait for the claim to commit,
-- and the claim wait for the move and read the state it wrote.
SELECT state
FROM sessions
WHERE id = @id::uuid
FOR SHARE;

-- name: ListClaimSessionGroups :many
SELECT g.id::uuid AS id
FROM ingress_backends b
JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
CROSS JOIN LATERAL unnest(ARRAY[f.ingress_gateway_group_id, f.previous_ingress_gateway_group_id]) AS g(id)
WHERE b.entity_type = 'session' AND b.entity_id = ANY(@session_ids::uuid[]) AND g.id IS NOT NULL;

-- name: LockClaimSessionFrontends :many
-- The frontends of the sessions that are not being released, locked in the order of their ids.
SELECT f.id::uuid AS id
FROM ingress_frontends f
JOIN ingress_backends b ON b.ingress_id = f.ingress_id
WHERE b.entity_type = 'session' AND b.entity_id = ANY(@session_ids::uuid[]) AND f.state <> 'releasing'
ORDER BY f.id
FOR UPDATE OF f;

-- name: DeleteUnwrittenClaimFrontends :many
-- A frontend is written outside once an external object is registered for it in
-- runtime_objects. The names, ports and logins go with the row.
DELETE FROM ingress_frontends f
WHERE f.id = ANY(@ids::uuid[])
  AND NOT EXISTS (
      SELECT 1 FROM runtime_objects o
      WHERE o.target_type = 'ingress_frontend' AND o.target_id = f.id)
RETURNING f.ingress_id::uuid AS ingress_id;

-- name: ReleaseClaimFrontends :exec
UPDATE ingress_frontends
SET state = 'releasing',
    failure_reason = NULL,
    changed_at = now(),
    updated_at = now()
WHERE id = ANY(@ids::uuid[]);

-- name: RecordTrafficApplied :exec
-- Records once for the present ratio of the deployment, when no ingress frontend of it waits to
-- apply, when that began: the later of the write of the ratio and the last change of the state of
-- a frontend, a release included. The write of a ratio calls it too, after it pends the
-- frontends, so a ratio no frontend waits for is recorded at its write. The caller holds the lock
-- of the deployment, which every writer of a ratio takes.
UPDATE deployments d
SET traffic_applied_at = GREATEST(w.at, (
    SELECT max(f.changed_at) FROM ingress_backends b JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
    WHERE b.entity_type = 'deployment' AND b.entity_id = d.id))
FROM (SELECT max(g.traffic_weight_changed_at)::timestamptz AS at FROM replica_groups g WHERE g.deployment_id = @id::uuid) w
WHERE d.id = @id::uuid AND w.at IS NOT NULL AND (d.traffic_applied_at IS NULL OR d.traffic_applied_at < w.at)
    AND NOT EXISTS (
        SELECT 1 FROM ingress_backends b JOIN ingress_frontends f ON f.ingress_id = b.ingress_id AND f.state = 'pending'
        WHERE b.entity_type = 'deployment' AND b.entity_id = d.id);

-- name: DeleteReleasedClaimFrontend :many
DELETE FROM ingress_frontends
WHERE id = @id::uuid AND state = 'releasing'
RETURNING ingress_id::uuid AS ingress_id;

-- name: LockClaimDeployment :one
SELECT state
FROM deployments
WHERE id = @id::uuid
FOR SHARE;

-- name: ListEmptyClaimBackendIngresses :many
-- The ingress of the backend when it has no frontend, and whether its deletion is wanted.
SELECT b.ingress_id::uuid AS id, (i.desired_state IS NOT DISTINCT FROM 'purged')::boolean AS purged
FROM ingress_backends b
JOIN ingresses i ON i.id = b.ingress_id
WHERE b.id = @id::uuid
  AND NOT EXISTS (SELECT 1 FROM ingress_frontends f WHERE f.ingress_id = b.ingress_id);

-- name: LockClaimTargetFrontends :exec
-- Every frontend of the target, locked in the order of their ids.
SELECT f.id
FROM ingress_backends b
JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
WHERE b.entity_type = @entity_type AND b.entity_id = @entity_id::uuid
ORDER BY f.id
FOR NO KEY UPDATE OF f;

-- name: LockClaimTargetResourceGroup :exec
-- The share lock makes a change of where the routes of the group go wait for the claim, and the
-- claim wait for the change.
SELECT id
FROM resource_groups
WHERE id IN (
    SELECT d.resource_group_id FROM deployments d WHERE d.id = @target::uuid
    UNION ALL
    SELECT s.resource_group_id FROM sessions s WHERE s.id = @target::uuid)
FOR SHARE;

-- name: ReleaseClaimTargetFrontends :exec
-- The rows are locked in the order of their ids, as every write of several frontends locks them.
WITH locked AS MATERIALIZED (
    SELECT f.id
    FROM ingress_frontends f
    JOIN ingress_backends b ON b.ingress_id = f.ingress_id
    WHERE b.entity_type = @entity_type AND b.entity_id = @entity_id::uuid AND f.state <> 'releasing'
    ORDER BY f.id
    FOR NO KEY UPDATE OF f)
UPDATE ingress_frontends
SET state = 'releasing',
    failure_reason = NULL,
    changed_at = now(),
    updated_at = now()
WHERE id IN (SELECT id FROM locked);

-- name: MarkClaimIngressesPurged :many
-- Returns those not wanted purged before.
UPDATE ingresses
SET desired_state = 'purged',
    updated_at = now()
WHERE id = ANY(@ids::uuid[]) AND desired_state IS NULL
RETURNING id::uuid AS id;

-- name: ListEmptyClaimIngresses :many
-- Those of the ingresses that have no frontend.
SELECT i.id::uuid AS id
FROM ingresses i
WHERE i.id = ANY(@ids::uuid[]) AND NOT EXISTS (SELECT 1 FROM ingress_frontends f WHERE f.ingress_id = i.id)
ORDER BY i.id;

-- name: ListClaimIngressGroups :many
-- The current and previous groups of the frontends of the ingress.
SELECT g.id::uuid AS id
FROM ingress_frontends f
CROSS JOIN LATERAL unnest(ARRAY[f.ingress_gateway_group_id, f.previous_ingress_gateway_group_id]) AS g(id)
WHERE f.ingress_id = @ingress_id::uuid AND g.id IS NOT NULL;

-- name: ReleaseClaimIngressFrontends :exec
-- The rows are locked in the order of their ids, as every write of several frontends locks them.
WITH locked AS MATERIALIZED (
    SELECT f.id
    FROM ingress_frontends f
    WHERE f.ingress_id = @ingress_id::uuid AND f.state <> 'releasing'
    ORDER BY f.id
    FOR NO KEY UPDATE)
UPDATE ingress_frontends
SET state = 'releasing',
    failure_reason = NULL,
    changed_at = now(),
    updated_at = now()
WHERE id IN (SELECT id FROM locked);

-- name: LockAddressFrontends :exec
SELECT f.id
FROM ingress_frontends f
WHERE f.id = ANY(@ids::uuid[])
ORDER BY f.id
FOR NO KEY UPDATE;

-- name: SetFrontendAddress :exec
-- An empty url keeps the one the frontend has. changed_at moves with the state.
UPDATE ingress_frontends
SET state = @state::text, failure_reason = NULLIF(@failure_reason::text, ''),
    url = COALESCE(NULLIF(@url::text, ''), url),
    changed_at = CASE WHEN state = @state::text THEN changed_at ELSE now() END, updated_at = now()
WHERE id = @id::uuid;

-- name: ListClaimGatewayChanges :many
-- The ingress gateway scopes to add to (added) and to take from the ingresses of ingress_ids. An
-- ingress is in the scope of each kubernetes ingress gateway, in the cluster of the resource group
-- of its target, of a group a frontend of it uses: the current one, of a releasing frontend too,
-- and the previous one while the frontend has a url. SearchIngressesOfGateway reads by the same
-- rule.
WITH wanted AS (
    SELECT n.id AS ingress_id, g.id AS ingress_gateway_id
    FROM ingresses n
    JOIN ingress_frontends f ON f.ingress_id = n.id
    CROSS JOIN LATERAL (VALUES (f.ingress_gateway_group_id),
        (CASE WHEN f.url IS NOT NULL THEN f.previous_ingress_gateway_group_id END)) AS u(group_id)
    LEFT JOIN deployments d ON n.entity_type = 'deployment' AND d.id = n.entity_id
    LEFT JOIN sessions s ON n.entity_type = 'session' AND s.id = n.entity_id
    JOIN resource_groups rg ON rg.id = COALESCE(d.resource_group_id, s.resource_group_id)
    JOIN ingress_gateways g ON g.ingress_gateway_group_id = u.group_id
        AND g.execution_environment_id = rg.execution_environment_id AND g.kind = 'kubernetes'
    WHERE n.id = ANY(@ingress_ids::uuid[])
), held AS (
    SELECT e.entity_id AS ingress_id, sc.entity_id AS ingress_gateway_id
    FROM virtual_entities e
    JOIN entity_memberships m ON m.member_entity_id = e.id AND NOT m.capped
    JOIN virtual_entities sc ON sc.id = m.virtual_entity_id AND sc.entity_type = 'ingress_gateway'
    WHERE e.entity_type = 'ingress' AND e.entity_id = ANY(@ingress_ids::uuid[])
)
SELECT a.ingress_id::uuid AS ingress_id, a.ingress_gateway_id::uuid AS ingress_gateway_id, true::boolean AS added
FROM (SELECT ingress_id, ingress_gateway_id FROM wanted EXCEPT SELECT ingress_id, ingress_gateway_id FROM held) AS a
UNION ALL
SELECT r.ingress_id::uuid, r.ingress_gateway_id::uuid, false::boolean
FROM (SELECT ingress_id, ingress_gateway_id FROM held EXCEPT SELECT ingress_id, ingress_gateway_id FROM wanted) AS r;

-- name: GetClaimSessionApp :one
-- An app of a session, the group saved for it and the ingress it has, each nil when there is none.
SELECT a.protocol,
       COALESCE(a.ingress_gateway_group_id, '00000000-0000-0000-0000-000000000000')::uuid AS saved_group,
       COALESCE(b.ingress_id, '00000000-0000-0000-0000-000000000000')::uuid AS ingress,
       (i.desired_state IS NOT DISTINCT FROM 'purged')::boolean AS purging
FROM session_apps a
LEFT JOIN ingress_backends b
    ON b.entity_type = 'session' AND b.entity_id = a.session_id AND b.app_name = a.name AND b.port IS NULL
LEFT JOIN ingresses i ON i.id = b.ingress_id
WHERE a.session_id = @session_id::uuid AND a.name = @name;
