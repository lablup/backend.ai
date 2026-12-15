-- The login sessions keep the hash of the token and an expiry, the login history refers to the
-- domain by its id, and the login client types, the client IP masking policies and the entity
-- shares take the value checks and the list indexes of the v2 API.

-- +goose Up

-- login_client_types: the list order.
CREATE INDEX ix_login_client_types_created_at ON public.login_client_types USING btree (created_at, id);
CREATE INDEX ix_login_client_types_updated_at ON public.login_client_types USING btree (updated_at, id);

-- login_sessions: a login session is not carried over (the token is stored as a hash now), the
-- history stays.
-- +goose StatementBegin
DO $$
DECLARE
    n bigint;
BEGIN
    SELECT count(*) INTO n FROM public.login_sessions;
    IF n > 0 THEN
        RAISE NOTICE 'deleted % login sessions: the token is stored as a hash now', n;
    END IF;
END
$$;
-- +goose StatementEnd
DELETE FROM public.login_sessions;
ALTER TABLE public.login_sessions
    DROP COLUMN session_token,
    DROP COLUMN access_key,
    ADD COLUMN token_hash bytea NOT NULL,
    ADD COLUMN expires_at timestamp with time zone NOT NULL,
    ALTER COLUMN status TYPE character varying(16);
ALTER TABLE public.login_sessions
    ADD CONSTRAINT uq_login_sessions_token_hash UNIQUE (token_hash),
    ADD CONSTRAINT ck_login_sessions_token_hash CHECK (octet_length(token_hash) = 32),
    ADD CONSTRAINT ck_login_sessions_status CHECK (status IN ('active', 'invalidated', 'revoked')),
    ADD CONSTRAINT ck_login_sessions_invalidated_at CHECK ((status = 'active') = (invalidated_at IS NULL));
DROP INDEX public.ix_login_sessions_user_id;
DROP INDEX public.ix_login_sessions_status;
CREATE INDEX ix_login_sessions_created_at ON public.login_sessions USING btree (created_at, id);
CREATE INDEX ix_login_sessions_invalidated_at ON public.login_sessions USING btree (invalidated_at);

-- login_history: the domain by its id. A domain that is gone leaves it NULL.
-- +goose StatementBegin
DO $$
DECLARE
    bad text;
BEGIN
    SELECT string_agg(DISTINCT h.result, ', ') INTO bad
    FROM public.login_history h
    WHERE h.result NOT IN (
        'success', 'failed_invalid_credentials', 'failed_user_inactive', 'failed_blocked', 'failed_password_expired',
        'failed_rejected_by_hook', 'failed_session_already_exists', 'logout', 'revoked_by_admin', 'revoked_by_user',
        'evicted', 'expired');
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'login history with a result outside the 12 values: %', bad;
    END IF;
END
$$;
-- +goose StatementEnd
DROP INDEX public.ix_login_history_user_id;
DROP INDEX public.ix_login_history_created_at;
ALTER TABLE public.login_history ADD COLUMN domain_id uuid;
UPDATE public.login_history h SET domain_id = d.id FROM public.domains d WHERE d.name = h.domain_name;
-- +goose StatementBegin
DO $$
DECLARE
    n bigint;
BEGIN
    SELECT count(*) INTO n FROM public.login_history WHERE domain_id IS NULL;
    IF n > 0 THEN
        RAISE NOTICE '% login history rows name a domain that is gone: domain_id stays NULL', n;
    END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE public.login_history DROP COLUMN domain_name;
ALTER TABLE public.login_history
    ADD CONSTRAINT fk_login_history_domain_id_domains FOREIGN KEY (domain_id) REFERENCES public.domains(id) ON DELETE SET NULL,
    ADD CONSTRAINT ck_login_history_result CHECK (result IN (
        'success', 'failed_invalid_credentials', 'failed_user_inactive', 'failed_blocked', 'failed_password_expired',
        'failed_rejected_by_hook', 'failed_session_already_exists', 'logout', 'revoked_by_admin', 'revoked_by_user',
        'evicted', 'expired'));
CREATE INDEX ix_login_history_created_at ON public.login_history USING btree (created_at, id);
CREATE INDEX ix_login_history_domain_id ON public.login_history USING btree (domain_id);

-- client_ip_masking_policies: the values, and the names of the two range checks.
-- +goose StatementBegin
DO $$
DECLARE
    bad text;
BEGIN
    SELECT string_agg(p.id::text || ' target_type ' || p.target_type || ' mode ' || p.mode, ', ' ORDER BY p.id) INTO bad
    FROM public.client_ip_masking_policies p
    WHERE p.target_type NOT IN ('default', 'login_history', 'audit_logs') OR p.mode NOT IN ('none', 'truncate', 'drop');
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'client IP masking policies with a target_type or a mode outside the values: %', bad;
    END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE public.client_ip_masking_policies
    ADD CONSTRAINT ck_client_ip_masking_policies_target_type CHECK (target_type IN ('default', 'login_history', 'audit_logs')),
    ADD CONSTRAINT ck_client_ip_masking_policies_mode CHECK (mode IN ('none', 'truncate', 'drop'));
ALTER TABLE public.client_ip_masking_policies RENAME CONSTRAINT ck_client_ip_masking_policies_ck_client_ip_masking_poli_3853 TO ck_client_ip_masking_policies_ipv4_prefix;
ALTER TABLE public.client_ip_masking_policies RENAME CONSTRAINT ck_client_ip_masking_policies_ck_client_ip_masking_poli_dec7 TO ck_client_ip_masking_policies_ipv6_prefix;

-- entity_shares: the five values of the status, and the list order.
-- +goose StatementBegin
DO $$
DECLARE
    bad text;
BEGIN
    SELECT string_agg(s.id::text || ' status ' || s.status, ', ' ORDER BY s.id) INTO bad
    FROM public.entity_shares s
    WHERE s.status NOT IN ('pending', 'accepted', 'rejected', 'canceled', 'revoked');
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'entity shares with a status outside pending, accepted, rejected, canceled and revoked: %', bad;
    END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE public.entity_shares
    ADD CONSTRAINT ck_entity_shares_status CHECK (status IN ('pending', 'accepted', 'rejected', 'canceled', 'revoked'));
CREATE INDEX ix_entity_shares_created_at ON public.entity_shares USING btree (created_at, id);
