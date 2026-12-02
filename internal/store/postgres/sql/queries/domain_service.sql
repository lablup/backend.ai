-- name: GetDomainIDByName :one
SELECT id
FROM domains
WHERE name = $1;
