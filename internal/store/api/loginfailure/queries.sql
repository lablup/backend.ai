-- name: RecordCredentialFailure :exec
INSERT INTO login_failures (kind, provider_slug, login_name, client_ip, fail_count, expires_at)
VALUES ('credential', @provider_slug::text, @login_name::text, @client_ip::inet, 1, now() + make_interval(secs => @block_seconds::double precision))
ON CONFLICT (provider_slug, login_name, client_ip) DO UPDATE
SET fail_count = CASE WHEN login_failures.expires_at <= now() THEN 1 ELSE login_failures.fail_count + 1 END,
    expires_at = CASE
        WHEN login_failures.expires_at <= now() THEN now() + make_interval(secs => @block_seconds::double precision)
        WHEN login_failures.fail_count + 1 > @allowed_fail_count::integer THEN login_failures.expires_at
        ELSE now() + make_interval(secs => @block_seconds::double precision)
    END;

-- name: RecordSecondFactorFailure :exec
INSERT INTO login_failures (kind, user_id, client_ip, fail_count, expires_at)
VALUES ('second_factor', @user_id::uuid, @client_ip::inet, 1, now() + make_interval(secs => @block_seconds::double precision))
ON CONFLICT (user_id, client_ip) DO UPDATE
SET fail_count = CASE WHEN login_failures.expires_at <= now() THEN 1 ELSE login_failures.fail_count + 1 END,
    expires_at = CASE
        WHEN login_failures.expires_at <= now() THEN now() + make_interval(secs => @block_seconds::double precision)
        WHEN login_failures.fail_count + 1 > @allowed_fail_count::integer THEN login_failures.expires_at
        ELSE now() + make_interval(secs => @block_seconds::double precision)
    END;

-- name: CredentialBlocked :one
SELECT EXISTS (
    SELECT 1
    FROM login_failures
    WHERE provider_slug = @provider_slug::text AND login_name = @login_name::text AND client_ip = @client_ip::inet
      AND fail_count >= @allowed_fail_count::integer AND expires_at > now()
);

-- name: SecondFactorBlocked :one
SELECT EXISTS (
    SELECT 1
    FROM login_failures
    WHERE user_id = @user_id::uuid AND client_ip = @client_ip::inet
      AND fail_count >= @allowed_fail_count::integer AND expires_at > now()
);

-- name: ClearCredentialFailures :exec
DELETE FROM login_failures
WHERE provider_slug = @provider_slug::text AND login_name = @login_name::text AND client_ip = @client_ip::inet;

-- name: ClearSecondFactorFailures :exec
DELETE FROM login_failures
WHERE user_id = @user_id::uuid AND client_ip = @client_ip::inet;

-- name: DeleteExpiredLoginFailures :exec
DELETE FROM login_failures
WHERE expires_at <= now();
