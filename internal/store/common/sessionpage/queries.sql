-- The pages of the sessions of a scope that lived after since, newest first. A page starts below
-- (before_at, before_id). The unfinished sessions (no terminated_at, the stopped ones included)
-- and those that ended since are read apart, so each reads an index.
-- name: SessionsOfUser :many
SELECT c.id, c.created_at FROM (
  (SELECT id, created_at FROM sessions
   WHERE user_id = sqlc.arg(user_id)::uuid
     AND terminated_at IS NULL
     AND (created_at, id) < (@before_at::timestamptz, @before_id::uuid)
   ORDER BY created_at DESC, id DESC
   LIMIT @page_size)
  UNION ALL
  (SELECT id, created_at FROM sessions
   WHERE user_id = sqlc.arg(user_id)::uuid
     AND terminated_at >= @since::timestamptz
     AND (created_at, id) < (@before_at::timestamptz, @before_id::uuid)
   ORDER BY created_at DESC, id DESC
   LIMIT @page_size)
) AS c
ORDER BY c.created_at DESC, c.id DESC
LIMIT @page_size;

-- name: SessionsOfProject :many
SELECT c.id, c.created_at FROM (
  (SELECT id, created_at FROM sessions
   WHERE project_id = sqlc.arg(project_id)::uuid
     AND terminated_at IS NULL
     AND (created_at, id) < (@before_at::timestamptz, @before_id::uuid)
   ORDER BY created_at DESC, id DESC
   LIMIT @page_size)
  UNION ALL
  (SELECT id, created_at FROM sessions
   WHERE project_id = sqlc.arg(project_id)::uuid
     AND terminated_at >= @since::timestamptz
     AND (created_at, id) < (@before_at::timestamptz, @before_id::uuid)
   ORDER BY created_at DESC, id DESC
   LIMIT @page_size)
) AS c
ORDER BY c.created_at DESC, c.id DESC
LIMIT @page_size;

-- name: SessionsOfDomain :many
SELECT c.id, c.created_at FROM (
  (SELECT s.id, s.created_at FROM sessions s JOIN projects p ON p.id = s.project_id
   WHERE p.domain_id = sqlc.arg(domain_id)::uuid
     AND s.terminated_at IS NULL
     AND (s.created_at, s.id) < (@before_at::timestamptz, @before_id::uuid)
   ORDER BY s.created_at DESC, s.id DESC
   LIMIT @page_size)
  UNION ALL
  (SELECT s.id, s.created_at FROM sessions s JOIN projects p ON p.id = s.project_id
   WHERE p.domain_id = sqlc.arg(domain_id)::uuid
     AND s.terminated_at >= @since::timestamptz
     AND (s.created_at, s.id) < (@before_at::timestamptz, @before_id::uuid)
   ORDER BY s.created_at DESC, s.id DESC
   LIMIT @page_size)
) AS c
ORDER BY c.created_at DESC, c.id DESC
LIMIT @page_size;

-- The deployments of a scope that ran a replica without a session in the time of the query, or are
-- approved to run such replicas (a replica is recorded only after its Pod started).

-- name: SessionlessDeploymentsOfUser :many
SELECT d.id FROM deployments d
WHERE d.owner_id = sqlc.arg(user_id)::uuid
  AND (EXISTS (SELECT 1 FROM replica_groups g WHERE g.deployment_id = d.id AND g.approved_replica_count > 0)
    OR EXISTS (SELECT 1 FROM replicas r WHERE r.deployment_id = d.id AND r.runtime_id IS NOT NULL
      AND r.created_at <= @until::timestamptz AND (r.terminated_at IS NULL OR r.terminated_at >= @since::timestamptz)))
ORDER BY d.id
LIMIT @page_size;

-- name: SessionlessDeploymentsOfProject :many
SELECT d.id FROM deployments d
WHERE d.project_id = sqlc.arg(project_id)::uuid
  AND (EXISTS (SELECT 1 FROM replica_groups g WHERE g.deployment_id = d.id AND g.approved_replica_count > 0)
    OR EXISTS (SELECT 1 FROM replicas r WHERE r.deployment_id = d.id AND r.runtime_id IS NOT NULL
      AND r.created_at <= @until::timestamptz AND (r.terminated_at IS NULL OR r.terminated_at >= @since::timestamptz)))
ORDER BY d.id
LIMIT @page_size;

-- name: SessionlessDeploymentsOfDomain :many
SELECT d.id FROM deployments d
WHERE EXISTS (SELECT 1 FROM projects p WHERE p.id = d.project_id AND p.domain_id = sqlc.arg(domain_id)::uuid)
  AND (EXISTS (SELECT 1 FROM replica_groups g WHERE g.deployment_id = d.id AND g.approved_replica_count > 0)
    OR EXISTS (SELECT 1 FROM replicas r WHERE r.deployment_id = d.id AND r.runtime_id IS NOT NULL
      AND r.created_at <= @until::timestamptz AND (r.terminated_at IS NULL OR r.terminated_at >= @since::timestamptz)))
ORDER BY d.id
LIMIT @page_size;
