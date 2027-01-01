-- name: LockKey :exec
-- Serializes the writes that name one key (an external account, a username, an email): the lock is held to the end of the transaction.
SELECT pg_advisory_xact_lock(hashtextextended(@key::text, 0));

-- name: GetLoginProvider :one
SELECT id, slug, enabled, provisioning, require_approval, trust_email, email_domains,
       create_domain_id, create_resource_policy_id, group_claim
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

-- awaits_approval is inferred: the instance created the user in its first login (the identity and
-- the user have one creation time) and no write changed the user after (updated_at is still
-- created_at). An administrator who edits any other field of the user before the first login after
-- the approval makes it false, and the login is ErrInactive.
-- name: GetAccount :one
SELECT u.id, u.role, u.is_active, u.state, u.domain_id,
       EXISTS (SELECT 1 FROM user_identities i WHERE i.user_id = u.id AND i.auth_provider_id = @auth_provider_id) AS has_identity,
       (u.updated_at = u.created_at
        AND EXISTS (SELECT 1 FROM user_identities i WHERE i.user_id = u.id AND i.auth_provider_id = @auth_provider_id AND i.created_at = u.created_at))::boolean AS awaits_approval
FROM users u
WHERE u.id = @id;

-- The row of the account of a link by email is locked before the decision reads it. FOR UPDATE,
-- not NO KEY UPDATE: it also blocks the insert of another identity of the user (its foreign key
-- check), so HasExternalIdentity reads what is committed.
-- name: LockEmailAccount :one
SELECT (lower(email) = lower(@email::text))::boolean AS email_matches, email_ownership_verified,
       (password IS NOT NULL)::boolean AS has_password, (totp_key IS NOT NULL OR totp_activated)::boolean AS has_totp
FROM users
WHERE id = @id
FOR UPDATE;

-- name: HasExternalIdentity :one
SELECT EXISTS (SELECT 1 FROM user_identities WHERE user_id = @user_id) AS found;

-- name: TakeOverAccount :exec
UPDATE users
SET password = NULL, need_password_change = false, password_changed_at = now(),
    totp_key = NULL, totp_activated = false, totp_activated_at = NULL, totp_last_step = NULL,
    email_ownership_verified = true, updated_at = now()
WHERE id = @id;

-- name: RevokeAccountLoginSessions :execrows
UPDATE login_sessions
SET status = 'revoked', invalidated_at = now()
WHERE user_id = @user_id AND status = 'active';

-- name: RevokeAccountTokens :execrows
UPDATE user_tokens
SET revoked_at = now()
WHERE user_id = @user_id AND revoked_at IS NULL;

-- name: DeleteAccountAppAccessTokens :many
DELETE FROM ingress_access_tokens
WHERE user_id = @user_id
RETURNING id;

-- A challenge of a login in progress would end in a session, or set a new password, after the
-- sessions were revoked.
-- name: DeleteAccountLoginChallenges :execrows
DELETE FROM login_challenges
WHERE user_id = @user_id;

-- name: DeleteAccountSSHKeys :execrows
DELETE FROM ssh_keypairs
WHERE user_id = @user_id;

-- name: InsertAccountRevokedHistory :exec
INSERT INTO login_history (user_id, domain_id, result, fail_reason)
SELECT @user_id, @domain_id, 'revoked_by_admin', @reason::text
FROM generate_series(1, @count::int);

-- The IdP verified the address of the account: the user owns it. It is never set back, and
-- updated_at stays (awaits_approval of GetAccount reads it).
-- name: ConfirmEmailOwnership :execrows
UPDATE users
SET email_ownership_verified = true
WHERE id = @id AND NOT email_ownership_verified AND lower(email) = lower(@email::text);

-- The email is compared in lower case (ix_users_lower_email). uq_users_email is on the exact value,
-- so more than one user can match: two rows are enough to tell.
-- name: FindUsersByEmail :many
SELECT id
FROM users
WHERE lower(email) = lower(@email::text)
ORDER BY id
LIMIT 2;

-- The username is compared as it is (uq_users_username serves it); the email in lower case
-- (ix_users_lower_email).
-- name: NameTaken :one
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
