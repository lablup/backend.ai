-- name: GetDomainByName :one
SELECT id, name
FROM domains
WHERE name = @name;

-- name: ListDomainsByIDs :many
SELECT id, name
FROM domains
WHERE id = ANY(@ids::uuid[]);

-- name: GetUser :one
SELECT id, domain_id
FROM users
WHERE id = @id;

-- name: GetProjectCreator :one
SELECT id, creator_id, domain_id
FROM projects
WHERE id = @id;
