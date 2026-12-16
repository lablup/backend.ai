-- name: RecordLoginFailure :exec
INSERT INTO login_failures (login_name, fail_count, expires_at)
VALUES (@login_name, 1, now() + make_interval(secs => @block_seconds::double precision))
ON CONFLICT (login_name) DO UPDATE
SET fail_count = CASE WHEN login_failures.expires_at <= now() THEN 1 ELSE login_failures.fail_count + 1 END,
    expires_at = CASE
        WHEN login_failures.expires_at <= now() THEN now() + make_interval(secs => @block_seconds::double precision)
        WHEN login_failures.fail_count + 1 > @allowed_fail_count::integer THEN login_failures.expires_at
        ELSE now() + make_interval(secs => @block_seconds::double precision)
    END;

-- name: LoginBlocked :one
SELECT EXISTS (
    SELECT 1
    FROM login_failures
    WHERE login_name = @login_name AND fail_count >= @allowed_fail_count::integer AND expires_at > now()
);

-- name: ClearLoginFailures :exec
DELETE FROM login_failures
WHERE login_name = @login_name;

-- name: DeleteExpiredLoginFailures :exec
DELETE FROM login_failures
WHERE expires_at <= now();
