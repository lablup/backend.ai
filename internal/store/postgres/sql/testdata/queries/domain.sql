-- name: GetDomain :one
SELECT id, name, description, is_default
FROM domains
WHERE id = @id;
