-- name: ListEnabledAuthProviders :many
SELECT id, slug, name, kind, enabled, require_second_factor, allowed_acrs, email_domains, settings, secret
FROM auth_providers
WHERE enabled
ORDER BY rank, id;

-- name: LookupAuthProviderBySlug :many
SELECT id, slug, name, kind, enabled, require_second_factor, allowed_acrs, email_domains, settings, secret
FROM auth_providers
WHERE slug = @slug;

-- name: LookupAuthProviderByID :many
SELECT id, slug, name, kind, enabled, require_second_factor, allowed_acrs, email_domains, settings, secret
FROM auth_providers
WHERE id = @id;

-- The candidates of a name: the user whose email or username is the name as it is, and the users
-- whose email is the name in lower case (`ix_users_lower_email`; `uq_users_email` is on the exact
-- value, so two users can differ in case only). `login.PickUser` picks one: an exact email, else an
-- exact username, else the one user of the lower case email, and none when two match. At most 3
-- rows are read: the exact ones come first, so 2 rows tell the ambiguity.
-- name: LookupLoginUserByName :many
SELECT u.id, u.domain_id, u.email, u.role, u.password, u.is_active AS active, (u.state = 'ready') AS ready, u.email_verified,
       u.need_password_change, u.totp_activated, p.max_concurrent_logins,
       (u.email = @name) AS exact_email, (u.username = @name) AS exact_username
FROM users u
LEFT JOIN resource_policies p ON p.id = u.resource_policy_id
WHERE u.email = @name OR u.username = @name OR lower(u.email) = lower(@name)
ORDER BY (u.email = @name) DESC, (u.username = @name) DESC, u.id
LIMIT 3;

-- name: LookupLoginUserByID :many
SELECT u.id, u.domain_id, u.email, u.role, u.password, u.is_active AS active, (u.state = 'ready') AS ready, u.email_verified,
       u.need_password_change, u.totp_activated, p.max_concurrent_logins
FROM users u
LEFT JOIN resource_policies p ON p.id = u.resource_policy_id
WHERE u.id = @id;

-- name: DeleteExpiredLoginChallenges :exec
DELETE FROM login_challenges
WHERE expires_at <= @now;

-- name: DeleteLoginChallengesOfStartCookie :exec
DELETE FROM login_challenges
WHERE start_cookie_hash = @start_cookie_hash;

-- name: CreateLoginChallenge :exec
INSERT INTO login_challenges (id, token_hash, start_cookie_hash, auth_provider_id, user_id, status, carry, created_at, expires_at)
VALUES (@id, @token_hash, @start_cookie_hash, @auth_provider_id, sqlc.narg(user_id), @status, sqlc.narg(carry)::text, @created_at, @expires_at);

-- name: GetLoginChallenge :many
SELECT id, auth_provider_id, user_id, status, carry
FROM login_challenges
WHERE token_hash = @token_hash AND start_cookie_hash = @start_cookie_hash AND expires_at > @now AND status <> 'redirect';

-- name: ConsumeLoginChallenge :many
DELETE FROM login_challenges
WHERE token_hash = @token_hash AND start_cookie_hash = @start_cookie_hash AND expires_at > @now AND status <> 'redirect'
RETURNING id, auth_provider_id, user_id, status, carry;

-- name: ConsumeLoginRedirect :many
DELETE FROM login_challenges
WHERE token_hash = @token_hash AND start_cookie_hash = @start_cookie_hash AND expires_at > @now AND status = 'redirect'
RETURNING id, auth_provider_id, carry;

-- name: ReissueLoginChallenge :many
UPDATE login_challenges
SET token_hash = @new_token_hash, expires_at = @expires_at
WHERE id = (
    SELECT c.id
    FROM login_challenges c
    WHERE c.start_cookie_hash = @start_cookie_hash AND c.expires_at > @now AND c.status <> 'redirect'
    ORDER BY c.created_at DESC, c.id DESC
    LIMIT 1
)
RETURNING id, auth_provider_id, user_id, status, carry;

-- The user row is locked before its sessions, as the revoke of loginsession does. NO KEY UPDATE
-- does not block the foreign key checks of the history rows of a logout, which lock no session
-- after the user.
-- name: LockLoginUser :many
SELECT u.id, u.domain_id, p.max_concurrent_logins
FROM users u
LEFT JOIN resource_policies p ON p.id = u.resource_policy_id
WHERE u.id = @id
FOR NO KEY UPDATE OF u;

-- The TOTP state of a user, locked as the end of a login locks the user.
-- name: LockLoginUserTOTP :many
SELECT totp_activated, totp_key, totp_last_step, password
FROM users
WHERE id = @id
FOR NO KEY UPDATE;

-- name: SetLoginUserTOTPKey :exec
UPDATE users
SET totp_key = @key, totp_activated = false, totp_activated_at = NULL, totp_last_step = NULL, updated_at = now()
WHERE id = @id;

-- name: ActivateLoginUserTOTP :exec
UPDATE users
SET totp_key = COALESCE(sqlc.narg(key)::text, totp_key), totp_activated = true, totp_activated_at = @now, totp_last_step = @step, updated_at = now()
WHERE id = @id;

-- name: SetLoginUserTOTPStep :exec
UPDATE users
SET totp_last_step = @step
WHERE id = @id;

-- name: ClearLoginUserTOTP :exec
UPDATE users
SET totp_key = NULL, totp_activated = false, totp_activated_at = NULL, totp_last_step = NULL, updated_at = now()
WHERE id = @id;

-- name: SetLoginUserPassword :exec
UPDATE users
SET password = @password, need_password_change = false, password_changed_at = now(), updated_at = now()
WHERE id = @id;

-- name: RehashLoginUserPassword :exec
UPDATE users
SET password = @password
WHERE id = @id AND password = @old_password;

-- name: RevokeLoginSessionsOfUser :many
UPDATE login_sessions
SET status = 'revoked', invalidated_at = now()
WHERE user_id = @user_id AND status = 'active'
RETURNING id;

-- name: EndLoginSessionsOfUser :many
UPDATE login_sessions
SET status = 'revoked', invalidated_at = now()
WHERE user_id = @user_id AND id = ANY(@ids::uuid[]) AND status = 'active'
RETURNING id;

-- name: CountActiveLoginSessions :one
SELECT count(*)
FROM login_sessions
WHERE user_id = @user_id AND status = 'active' AND expires_at > @now;

-- name: ListActiveLoginSessions :many
SELECT s.id, t.name AS client_type, s.client_ip, s.created_at, s.last_accessed_at
FROM login_sessions s
LEFT JOIN login_client_types t ON t.id = s.login_client_type_id
WHERE s.user_id = @user_id AND s.status = 'active' AND s.expires_at > @now
ORDER BY s.created_at DESC, s.id DESC;

-- name: CreateLoginSession :exec
INSERT INTO login_sessions (id, user_id, token_hash, created_at, expires_at, auth_provider_id, client_ip, external_session_ref, id_token)
VALUES (@id, @user_id, @token_hash, @created_at, @expires_at, @auth_provider_id, sqlc.narg(client_ip)::inet, sqlc.narg(external_session_ref), sqlc.narg(id_token));

-- name: RevokeLoginSessionByToken :many
UPDATE login_sessions
SET status = 'revoked', invalidated_at = now()
WHERE token_hash = @token_hash AND status = 'active' AND expires_at > @now
RETURNING id, user_id, auth_provider_id, external_session_ref, id_token;

-- name: LookupUserIdentityOfUser :many
SELECT issuer, subject
FROM user_identities
WHERE auth_provider_id = @auth_provider_id AND user_id = @user_id;

-- name: LookupUserOfIdentity :many
SELECT user_id
FROM user_identities
WHERE auth_provider_id = @auth_provider_id AND issuer = @issuer AND subject = @subject;

-- name: ListUsersOfExternalSession :many
SELECT DISTINCT user_id
FROM login_sessions
WHERE auth_provider_id = @auth_provider_id AND external_session_ref = @external_session_ref AND status = 'active'
ORDER BY user_id;

-- name: RevokeExternalLoginSessions :many
UPDATE login_sessions
SET status = 'revoked', invalidated_at = now()
WHERE user_id = @user_id AND auth_provider_id = @auth_provider_id AND status = 'active'
  AND (@external_session_ref::text = '' OR external_session_ref = @external_session_ref::text)
RETURNING id;

-- name: FindActiveLoginSessionUser :many
SELECT user_id
FROM login_sessions
WHERE token_hash = @token_hash AND status = 'active' AND expires_at > @now;

-- The logout locks the user before the session, as the revoke of loginsession does.
-- name: LockLoginUserDomain :many
SELECT domain_id
FROM users
WHERE id = @id
FOR SHARE;

-- name: InsertLoginHistoryRows :exec
INSERT INTO login_history (user_id, domain_id, result, fail_reason, client_ip)
SELECT @user_id, @domain_id, @result, sqlc.narg(fail_reason)::text, (sqlc.narg(client_ip)::text)::inet
FROM generate_series(1, @count::int);

-- name: ListLoginHistoryMaskingPolicies :many
SELECT target_type, mode, ipv4_prefix, ipv6_prefix
FROM client_ip_masking_policies
WHERE target_type IN ('default', 'login_history');

-- name: LookupLoginSessionByToken :many
SELECT s.id, s.user_id, (s.status = 'active') AS session_active, s.expires_at, s.last_accessed_at, s.created_at,
       u.role, u.domain_id, u.is_active AS user_active, (u.state = 'ready') AS user_ready, u.email_verified AS user_email_verified
FROM login_sessions s
JOIN users u ON u.id = s.user_id
WHERE s.token_hash = @token_hash;

-- name: LookupLoginSessionByID :many
SELECT s.id, s.user_id, (s.status = 'active') AS session_active, s.expires_at, s.last_accessed_at, s.created_at,
       u.role, u.domain_id, u.is_active AS user_active, (u.state = 'ready') AS user_ready, u.email_verified AS user_email_verified
FROM login_sessions s
JOIN users u ON u.id = s.user_id
WHERE s.id = @id;

-- name: TouchLoginSession :exec
UPDATE login_sessions
SET last_accessed_at = @now
WHERE id = @id AND status = 'active' AND (last_accessed_at IS NULL OR last_accessed_at <= @before);
