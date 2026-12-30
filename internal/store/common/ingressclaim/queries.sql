-- name: GetSessionTargetScopes :one
SELECT p.domain_id::uuid AS domain_id, p.id::uuid AS project_id
FROM sessions s
JOIN projects p ON p.id = s.project_id
WHERE s.id = @id::uuid;

-- name: GetDeploymentTargetScopes :one
SELECT domain_id::uuid AS domain_id, project_id::uuid AS project_id
FROM deployments
WHERE id = @id::uuid;

-- name: LockClaimGroup :one
-- The share lock makes an update of the pool or the client networks of the group wait for the
-- claim to commit, and the claim wait for the update.
SELECT https_ports, tcp_ports, (cardinality(allowed_client_ips) > 0)::boolean AS restricts_clients
FROM ingress_groups
WHERE id = @id::uuid
FOR SHARE;

-- name: CountClaimGroupHolders :one
SELECT count(*)
FROM entity_ingress_group_relations
WHERE ingress_group_id = @ingress_group_id::uuid
  AND ((entity_type = 'domain' AND entity_id = @domain_id::uuid)
    OR (entity_type = 'project' AND entity_id = @project_id::uuid));

-- name: UpsertClaimBackend :one
-- The update of nothing returns the backend that is there and locks it.
INSERT INTO ingress_backends (entity_type, entity_id, app_name, port)
VALUES (@entity_type, @entity_id::uuid, sqlc.narg(app_name), sqlc.narg(port))
ON CONFLICT (entity_type, entity_id, app_name, port) DO UPDATE SET entity_type = excluded.entity_type
RETURNING id::uuid AS id;

-- name: InsertClaimFrontend :one
-- A frontend with no name takes its id without `-`.
INSERT INTO ingress_frontends (id, ingress_backend_id, ingress_group_id, subdomain, port)
SELECT n.id, @ingress_backend_id::uuid, @ingress_group_id::uuid,
       COALESCE(sqlc.narg(subdomain)::text, replace(n.id::text, '-', '')), @port::integer
FROM (SELECT uuid_generate_v7() AS id) AS n
RETURNING id::uuid AS id, subdomain;

-- name: DeleteClaimFrontend :exec
DELETE FROM ingress_frontends
WHERE id = @id::uuid;

-- name: InsertSubdomainClaim :execrows
INSERT INTO ingress_frontend_subdomains (ingress_group_id, subdomain, ingress_frontend_id)
VALUES (@ingress_group_id::uuid, @subdomain, @ingress_frontend_id::uuid)
ON CONFLICT DO NOTHING;

-- name: InsertPortClaim :execrows
INSERT INTO ingress_frontend_ports (ingress_group_id, port, ingress_frontend_id)
VALUES (@ingress_group_id::uuid, @port, @ingress_frontend_id::uuid)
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
      WHERE c.ingress_group_id = @ingress_group_id::uuid AND c.port = p.port AND c.port <> 443)
ORDER BY p.port
LIMIT 1;

-- name: SetClaimFrontendPort :exec
UPDATE ingress_frontends
SET port = @port
WHERE id = @id::uuid;
