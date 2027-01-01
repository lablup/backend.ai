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
