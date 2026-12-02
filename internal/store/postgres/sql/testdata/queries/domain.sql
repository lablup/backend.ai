-- name: GetDomain :one
SELECT id, name, description, is_active
FROM domains
WHERE id = @id;
