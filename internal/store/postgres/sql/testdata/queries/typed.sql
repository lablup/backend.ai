-- name: GetDomainByName :one
SELECT id, name
FROM domains
WHERE name = @name;

-- name: ListDomainsByIDs :many
SELECT id, name
FROM domains
WHERE id = ANY(@ids::uuid[]);

-- name: GetUser :one
SELECT uuid, domain_id, domain_name
FROM users
WHERE uuid = @id;

-- name: GetGroupCreator :one
SELECT id, creator_id, domain_name
FROM groups
WHERE id = @id;
