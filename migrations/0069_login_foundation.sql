-- The tables and the column changes of the login methods (BEP-1101): the login method instances
-- (`auth_providers`), the external identity of a user (`user_identities`), the one-time state
-- between the steps of a login (`login_challenges`), the failure count of the new keys, the
-- rejection reasons of the login history, the source of a project membership and the external
-- session of a login session, the second factor key of a user and the built-in password
-- instance.

-- +goose Up

-- auth_providers: one row per login method instance. `kind` is the entity extension name
-- (BEP-1096, entity kind `auth_provider`) and `settings` and `secret` are the values of that
-- extension. The policy that core reads is in the common columns. `group_claim` is the name of
-- the claim that lists the groups of the user; `auth_provider_project_relations` (below) maps a
-- value of that claim to a project. Core reads them for the membership sync and for the projects
-- of a user it creates. `role_cap` and `create_role` are `user` or `admin`: a login never gives a
-- monitor or a superadmin. The password instance `password`
-- (inserted below) is built in: its slug is reserved, it is never deleted and its kind never
-- changes. It can be disabled; while it is disabled only a superadmin logs in with it.
CREATE TABLE public.auth_providers (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    slug character varying(64) NOT NULL,
    kind character varying(64) NOT NULL,
    name character varying(256) NOT NULL,
    rank integer DEFAULT 0 NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    provisioning character varying(32) DEFAULT 'deny' NOT NULL,
    require_approval boolean DEFAULT false NOT NULL,
    role_cap character varying(16) DEFAULT 'user' NOT NULL,
    require_second_factor boolean DEFAULT false NOT NULL,
    allowed_acrs text[] DEFAULT '{}' NOT NULL,
    trust_email boolean DEFAULT false NOT NULL,
    email_domains text[] DEFAULT '{}' NOT NULL,
    create_domain_id uuid,
    create_role character varying(16),
    create_resource_policy_id uuid,
    group_claim character varying(256),
    settings jsonb DEFAULT '{}' NOT NULL,
    secret text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_auth_providers PRIMARY KEY (id),
    CONSTRAINT uq_auth_providers_slug UNIQUE (slug),
    CONSTRAINT fk_auth_providers_create_domain_id_domains FOREIGN KEY (create_domain_id) REFERENCES public.domains(id) ON DELETE RESTRICT,
    CONSTRAINT fk_auth_providers_create_resource_policy_id_resource_policies FOREIGN KEY (create_resource_policy_id) REFERENCES public.resource_policies(id) ON DELETE RESTRICT,
    CONSTRAINT ck_auth_providers_slug CHECK (slug ~ '^[a-z][a-z0-9_-]*$'),
    CONSTRAINT ck_auth_providers_kind CHECK (kind ~ '^[a-z][a-z0-9_-]*$'),
    CONSTRAINT ck_auth_providers_name CHECK (char_length(name) BETWEEN 1 AND 256),
    CONSTRAINT ck_auth_providers_provisioning CHECK (provisioning IN ('deny', 'reauth_link', 'trusted_email_link', 'create')),
    CONSTRAINT ck_auth_providers_role_cap CHECK (role_cap IN ('user', 'admin')),
    CONSTRAINT ck_auth_providers_create_role CHECK (create_role IN ('user', 'admin')),
    CONSTRAINT ck_auth_providers_create_role_cap CHECK (create_role IS NULL OR role_cap = 'admin' OR create_role = 'user'),
    CONSTRAINT ck_auth_providers_create_template CHECK (provisioning <> 'create' OR (create_domain_id IS NOT NULL AND create_role IS NOT NULL AND create_resource_policy_id IS NOT NULL)),
    CONSTRAINT ck_auth_providers_group_claim CHECK (group_claim IS NULL OR char_length(group_claim) >= 1),
    CONSTRAINT ck_auth_providers_settings_object CHECK (jsonb_typeof(settings) = 'object'),
    CONSTRAINT ck_auth_providers_settings_size CHECK (octet_length(settings::text) <= 8192)
);

CREATE INDEX ix_auth_providers_settings ON public.auth_providers USING gin (settings jsonb_path_ops);
CREATE INDEX ix_auth_providers_created_at ON public.auth_providers USING btree (created_at, id);
CREATE INDEX ix_auth_providers_updated_at ON public.auth_providers USING btree (updated_at, id);
CREATE INDEX ix_auth_providers_name ON public.auth_providers USING btree (name, id);
CREATE INDEX ix_auth_providers_rank ON public.auth_providers USING btree (rank, id);
CREATE INDEX ix_auth_providers_create_domain_id ON public.auth_providers USING btree (create_domain_id) WHERE create_domain_id IS NOT NULL;
CREATE INDEX ix_auth_providers_create_resource_policy_id ON public.auth_providers USING btree (create_resource_policy_id) WHERE create_resource_policy_id IS NOT NULL;

-- auth_provider_project_relations: the projects a value of the group claim of an instance maps
-- to. The membership sync adds a user to the projects of the values the user has.
CREATE TABLE public.auth_provider_project_relations (
    auth_provider_id uuid NOT NULL,
    group_value character varying(256) NOT NULL,
    project_id uuid NOT NULL,
    CONSTRAINT pk_auth_provider_project_relations PRIMARY KEY (auth_provider_id, group_value, project_id),
    CONSTRAINT fk_auth_provider_project_relations_auth_provider_id_auth_providers FOREIGN KEY (auth_provider_id) REFERENCES public.auth_providers(id) ON DELETE CASCADE,
    CONSTRAINT fk_auth_provider_project_relations_project_id_projects FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE,
    CONSTRAINT ck_auth_provider_project_relations_group_value CHECK (char_length(group_value) >= 1)
);

CREATE INDEX ix_auth_provider_project_relations_project_id ON public.auth_provider_project_relations USING btree (project_id);

-- user_identities: an external account linked to a user. `refresh_token` is the refresh token
-- of the account at the IdP, one for each identity, encrypted as `domain/secret` does
-- (associated data `user_identities.refresh_token` and the row id). The login and a recheck that
-- returns a new token replace it. A user is found by (instance, issuer,
-- subject), never by email. A user has at most one identity of an instance. An instance with
-- identities is not deleted: disable it instead.
CREATE TABLE public.user_identities (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    auth_provider_id uuid NOT NULL,
    issuer character varying(2048) NOT NULL,
    subject character varying(512) NOT NULL,
    user_id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    rechecked_at timestamp with time zone DEFAULT now() NOT NULL,
    recheck_unavailable_count integer DEFAULT 0 NOT NULL,
    refresh_token text,
    CONSTRAINT pk_user_identities PRIMARY KEY (id),
    CONSTRAINT uq_user_identities_external UNIQUE (auth_provider_id, issuer, subject),
    CONSTRAINT uq_user_identities_user UNIQUE (auth_provider_id, user_id),
    CONSTRAINT fk_user_identities_auth_provider_id_auth_providers FOREIGN KEY (auth_provider_id) REFERENCES public.auth_providers(id) ON DELETE RESTRICT,
    CONSTRAINT fk_user_identities_user_id_users FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT ck_user_identities_issuer CHECK (char_length(issuer) >= 1),
    CONSTRAINT ck_user_identities_subject CHECK (char_length(subject) >= 1),
    CONSTRAINT ck_user_identities_recheck_unavailable_count CHECK (recheck_unavailable_count >= 0)
);

CREATE INDEX ix_user_identities_user_id ON public.user_identities USING btree (user_id, created_at, id);
-- The recheck of an instance takes the identities that were checked longest ago.
-- `recheck_unavailable_count` is the number of rechecks in a row that found the IdP unavailable.
CREATE INDEX ix_user_identities_recheck ON public.user_identities USING btree (auth_provider_id, rechecked_at);

-- login_challenges: the state between two requests of one login. The row is used once (the
-- request that uses it deletes it) and is accepted only with the login-start cookie of the
-- browser that started the login: `start_cookie_hash` is the SHA-256 hash of that cookie and
-- `token_hash` the hash of the challenge the client sends back (the state of a redirect method).
-- `status` is the step the client is on: `redirect` while the browser is at the IdP, else the
-- LoginStep status. `carry` is what a plugin or core keeps for the next step, encrypted as
-- `domain/secret` does (associated data `login_challenges.carry` and the row id).
CREATE TABLE public.login_challenges (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    token_hash bytea NOT NULL,
    start_cookie_hash bytea NOT NULL,
    auth_provider_id uuid NOT NULL,
    user_id uuid,
    status character varying(32) NOT NULL,
    carry text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    CONSTRAINT pk_login_challenges PRIMARY KEY (id),
    CONSTRAINT uq_login_challenges_token_hash UNIQUE (token_hash),
    CONSTRAINT fk_login_challenges_auth_provider_id_auth_providers FOREIGN KEY (auth_provider_id) REFERENCES public.auth_providers(id) ON DELETE CASCADE,
    CONSTRAINT fk_login_challenges_user_id_users FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT ck_login_challenges_token_hash CHECK (octet_length(token_hash) = 32),
    CONSTRAINT ck_login_challenges_start_cookie_hash CHECK (octet_length(start_cookie_hash) = 32),
    CONSTRAINT ck_login_challenges_status CHECK (status IN (
        'redirect', 'second_factor_required', 'second_factor_setup_required', 'input_required',
        'password_change_required', 'link_required', 'session_limit')),
    CONSTRAINT ck_login_challenges_expires_at CHECK (expires_at > created_at)
);

CREATE INDEX ix_login_challenges_start_cookie_hash ON public.login_challenges USING btree (start_cookie_hash, created_at DESC);
CREATE INDEX ix_login_challenges_expires_at ON public.login_challenges USING btree (expires_at);
CREATE INDEX ix_login_challenges_auth_provider_id ON public.login_challenges USING btree (auth_provider_id);
CREATE INDEX ix_login_challenges_user_id ON public.login_challenges USING btree (user_id) WHERE user_id IS NOT NULL;

-- login_failures: the key is (instance slug, entered name, client IP) for a credential failure
-- and (user, client IP) for a second factor failure. A count of the old key has no instance and
-- no address, so the counts are dropped: they expire within the block time anyway.
-- +goose StatementBegin
DO $$
DECLARE
    n bigint;
BEGIN
    SELECT count(*) INTO n FROM public.login_failures;
    IF n > 0 THEN
        RAISE NOTICE 'deleted % login failure counts: the key has an instance and a client IP now', n;
    END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE public.login_failures;
CREATE TABLE public.login_failures (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    kind character varying(16) NOT NULL,
    provider_slug character varying(64),
    login_name character varying(256),
    user_id uuid,
    client_ip inet NOT NULL,
    fail_count integer NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    CONSTRAINT pk_login_failures PRIMARY KEY (id),
    CONSTRAINT fk_login_failures_user_id_users FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT ck_login_failures_fail_count CHECK (fail_count > 0),
    CONSTRAINT ck_login_failures_key CHECK (
        (kind = 'credential' AND provider_slug IS NOT NULL AND login_name IS NOT NULL)
        OR (kind = 'second_factor' AND user_id IS NOT NULL AND provider_slug IS NULL AND login_name IS NULL))
);

-- `login_name` is the entered name in lower case and NFKC (`loginfailure.CredentialKey`). A
-- credential row has `user_id` once the name is known to belong to a user, so the unblock of
-- the user deletes it. The two keys are partial unique indexes; an upsert names the predicate.
CREATE UNIQUE INDEX uq_login_failures_credential ON public.login_failures USING btree (provider_slug, login_name, client_ip) WHERE kind = 'credential';
CREATE UNIQUE INDEX uq_login_failures_second_factor ON public.login_failures USING btree (user_id, client_ip) WHERE kind = 'second_factor';
CREATE INDEX ix_login_failures_login_name ON public.login_failures USING btree (login_name) WHERE login_name IS NOT NULL;
CREATE INDEX ix_login_failures_user_id ON public.login_failures USING btree (user_id) WHERE user_id IS NOT NULL;
CREATE INDEX ix_login_failures_expires_at ON public.login_failures USING btree (expires_at);

-- login_history: a rejection by a hook is gone with the hooks. The rows move to the rejection by
-- a policy, and a rejection by a conflict of the user is new.
-- +goose StatementBegin
DO $$
DECLARE
    n bigint;
BEGIN
    SELECT count(*) INTO n FROM public.login_history WHERE result = 'failed_rejected_by_hook';
    IF n > 0 THEN
        RAISE NOTICE '% login history rows of failed_rejected_by_hook became failed_rejected_by_policy', n;
    END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE public.login_history DROP CONSTRAINT ck_login_history_result;
UPDATE public.login_history SET result = 'failed_rejected_by_policy' WHERE result = 'failed_rejected_by_hook';
ALTER TABLE public.login_history
    ADD CONSTRAINT ck_login_history_result CHECK (result IN (
        'success', 'failed_invalid_credentials', 'failed_user_inactive', 'failed_blocked', 'failed_password_expired',
        'failed_rejected_by_policy', 'failed_rejected_by_conflict', 'failed_session_already_exists', 'logout',
        'revoked_by_admin', 'revoked_by_user', 'evicted', 'expired'));

-- entity_memberships: the instance a membership came from. The sync of an instance adds and
-- removes only the memberships of its own. A membership whose instance is deleted stays as a
-- membership that no instance owns.
ALTER TABLE public.entity_memberships
    ADD COLUMN source_auth_provider_id uuid,
    ADD CONSTRAINT fk_entity_memberships_source_auth_provider_id_auth_providers FOREIGN KEY (source_auth_provider_id) REFERENCES public.auth_providers(id) ON DELETE SET NULL;
CREATE INDEX ix_entity_memberships_source ON public.entity_memberships USING btree (source_auth_provider_id, member_entity_id) WHERE source_auth_provider_id IS NOT NULL;

-- login_sessions: the instance a session logged in with, the reference of the session at the
-- IdP (the id of a back-channel logout), the ID token of the login, kept for the logout request
-- of the IdP and encrypted as `domain/secret` does (associated data `login_sessions.id_token` and
-- the row id; the refresh token is in `user_identities`), and the client address the
-- session logged in from (`client_ip`; the session list shows it masked by the client IP masking
-- policy of the user, and the session_limit step lists it to tell the sessions apart). A session whose instance is deleted keeps
-- its lifetime and is no longer rechecked.
ALTER TABLE public.login_sessions
    ADD COLUMN auth_provider_id uuid,
    ADD COLUMN external_session_ref character varying(512),
    ADD COLUMN id_token text,
    ADD COLUMN client_ip inet,
    ADD CONSTRAINT fk_login_sessions_auth_provider_id_auth_providers FOREIGN KEY (auth_provider_id) REFERENCES public.auth_providers(id) ON DELETE SET NULL;
CREATE INDEX ix_login_sessions_auth_provider_id ON public.login_sessions USING btree (auth_provider_id, external_session_ref) WHERE auth_provider_id IS NOT NULL;

-- users.totp_key: the key holds the encrypted form of `domain/secret` (associated data
-- `users.totp_key`), which does not fit in 32 characters. A key stored as plain text stays
-- readable (the plain form), the secret re-encryption pass encrypts it, and no TOTP
-- registration is reset. `totp_last_step` is the last time step a code was accepted for; a code
-- of a step that is not newer is refused.
ALTER TABLE public.users
    ALTER COLUMN totp_key TYPE text,
    ADD COLUMN totp_last_step bigint;

-- The built-in password instance. Its slug is reserved, it is never deleted and its kind never
-- changes (authprovider.BuiltinPasswordSlug). A database that has the row is left as it is.
INSERT INTO public.auth_providers (slug, kind, name, rank)
VALUES ('password', 'password', 'Password', 0)
ON CONFLICT (slug) DO NOTHING;

-- The login sessions that exist were all made with a password login: they belong to the
-- built-in instance, so a recheck and a logout find it.
UPDATE public.login_sessions
SET auth_provider_id = (SELECT id FROM public.auth_providers WHERE slug = 'password')
WHERE auth_provider_id IS NULL;
