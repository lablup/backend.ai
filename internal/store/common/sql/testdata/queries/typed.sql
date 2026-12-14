-- name: GetDomainByName :one
SELECT id, name
FROM domains
WHERE name = @name;

-- name: ListDomainsByIDs :many
SELECT id, name
FROM domains
WHERE id = ANY(@ids::uuid[]);

-- name: GetUser :one
SELECT id, domain_id, domain_name
FROM users
WHERE id = @id;

-- name: GetProjectCreator :one
SELECT id, creator_id, domain_name
FROM projects
WHERE id = @id;
