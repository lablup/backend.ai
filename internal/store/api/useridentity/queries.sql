-- name: LockKey :exec
-- Serializes the writes that name one key (an external account, a username, an email): the lock is held to the end of the transaction.
SELECT pg_advisory_xact_lock(hashtextextended(@key::text, 0));

-- name: GetLoginProvider :one
SELECT id, slug, enabled, provisioning, require_approval, role_cap, trust_email, email_domains,
       create_domain_id, create_role, create_resource_policy_id, group_claim
FROM auth_providers
WHERE id = @id;

-- name: LockUserIdentity :one
SELECT id, user_id
FROM user_identities
WHERE auth_provider_id = @auth_provider_id AND issuer = @issuer AND subject = @subject
FOR UPDATE;

-- name: InsertUserIdentity :exec
INSERT INTO user_identities (id, auth_provider_id, issuer, subject, user_id, refresh_token)
VALUES (@id, @auth_provider_id, @issuer, @subject, @user_id, sqlc.narg(refresh_token));

-- A login is a check of the identity: it replaces the refresh token and clears the count of the
-- rechecks that found the IdP unavailable.
-- name: TouchUserIdentity :exec
UPDATE user_identities
SET refresh_token = sqlc.narg(refresh_token), rechecked_at = now(), recheck_unavailable_count = 0
WHERE id = @id;

-- awaits_approval: the instance created the user in its first login (the identity and the user
-- have one creation time) and no write changed the user after (updated_at is still created_at).
-- name: GetAccount :one
SELECT u.id, u.role, u.is_active, u.state, u.domain_id,
       EXISTS (SELECT 1 FROM user_identities i WHERE i.user_id = u.id AND i.auth_provider_id = @auth_provider_id) AS has_identity,
       (u.updated_at = u.created_at
        AND EXISTS (SELECT 1 FROM user_identities i WHERE i.user_id = u.id AND i.auth_provider_id = @auth_provider_id AND i.created_at = u.created_at))::boolean AS awaits_approval
FROM users u
WHERE u.id = @id;

-- The email is compared in lower case. users.email has an index on the exact value only.
-- name: FindUserByEmail :one
/* @sqlc-vet-disable */
SELECT id
FROM users
WHERE lower(email) = lower(@email::text);

-- The email is compared in lower case. users.email has an index on the exact value only.
-- name: NameTaken :one
/* @sqlc-vet-disable */
SELECT (EXISTS (SELECT 1 FROM users AS un WHERE un.username = @username::text)
    OR EXISTS (SELECT 1 FROM users AS ue WHERE lower(ue.email) = lower(@email::text)))::boolean AS taken;

-- name: ListSourceProjects :many
SELECT pv.entity_id AS project_id
FROM entity_memberships AS em
JOIN virtual_entities AS uv ON uv.id = em.member_entity_id AND uv.entity_type = 'user' AND uv.entity_id = @user_id
JOIN virtual_entities AS pv ON pv.id = em.virtual_entity_id AND pv.entity_type = 'project'
WHERE em.source_auth_provider_id = @auth_provider_id
ORDER BY pv.entity_id;

-- The projects the groups map to that the instance gives: the general projects of the domain of
-- the user that are ready.
-- name: ListMappedProjects :many
SELECT DISTINCT r.project_id
FROM auth_provider_project_relations AS r
JOIN projects AS p ON p.id = r.project_id
WHERE r.auth_provider_id = @auth_provider_id AND r.group_value = ANY(@group_values::text[])
  AND p.domain_id = @domain_id AND p.type = 'general' AND p.state = 'ready'
ORDER BY r.project_id;

-- name: MarkMembershipSource :exec
UPDATE entity_memberships
SET source_auth_provider_id = @auth_provider_id
WHERE virtual_entity_id = (SELECT v.id FROM virtual_entities AS v WHERE v.entity_type = 'project' AND v.entity_id = @project_id)
  AND member_entity_id = (SELECT v.id FROM virtual_entities AS v WHERE v.entity_type = 'user' AND v.entity_id = @user_id)
  AND source_auth_provider_id IS NULL;
