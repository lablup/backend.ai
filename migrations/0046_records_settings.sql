-- The audit logs, the entity labels, the error logs, the notifications and the retention
-- policies take the shape of the v2 API, and `event_logs` goes: nothing reads it.
-- The audit log conversion of `triggered_by` rewrites the whole table and locks it: enable the
-- retention of the `logs` category first on a database with many rows.

-- +goose Up

-- audit_logs: the lookup columns go, triggered_by is the id of the user.
-- +goose StatementBegin
DO $$
DECLARE
    bad text;
    lost bigint;
BEGIN
    SELECT string_agg(DISTINCT a.status, ', ') INTO bad
    FROM public.audit_logs a
    WHERE a.status NOT IN ('success', 'denied', 'error');
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'audit logs with a status outside success, denied and error: %', bad;
    END IF;

    SELECT count(*) INTO lost
    FROM public.audit_logs a
    WHERE a.triggered_by IS NOT NULL
      AND a.triggered_by !~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$';
    RAISE NOTICE 'audit_logs.triggered_by is not a UUID in % rows: set to NULL', lost;
END
$$;
-- +goose StatementEnd
DROP INDEX public.ix_audit_logs_created_at;
DROP INDEX public.ix_audit_logs_entity_id;
DROP INDEX public.ix_audit_logs_entity_type;
DROP INDEX public.ix_audit_logs_lookup;
-- +goose StatementBegin
DO $$
DECLARE
    dropped bigint;
BEGIN
    SELECT count(*) INTO dropped FROM public.audit_logs WHERE lookup_kind IS NOT NULL OR lookup_key IS NOT NULL;
    RAISE NOTICE 'dropped audit_logs.lookup_kind and lookup_key of % audit logs', dropped;
END
$$;
-- +goose StatementEnd
ALTER TABLE public.audit_logs
    DROP COLUMN lookup_kind,
    DROP COLUMN lookup_key,
    ALTER COLUMN triggered_by TYPE uuid USING (
        CASE WHEN triggered_by ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$' THEN triggered_by::uuid END),
    ADD CONSTRAINT ck_audit_logs_status CHECK (status IN ('success', 'denied', 'error'));
CREATE INDEX ix_audit_logs_created_at ON public.audit_logs USING btree (created_at, id);
CREATE INDEX ix_audit_logs_entity ON public.audit_logs USING btree (entity_type, entity_id, created_at DESC, id DESC);
CREATE INDEX ix_audit_logs_triggered_by ON public.audit_logs USING btree (triggered_by, created_at DESC, id DESC);
CREATE INDEX ix_audit_logs_action_id ON public.audit_logs USING btree (action_id);
-- The unique constraint uq_audit_log_scope starts with the same column.
DROP INDEX public.ix_audit_log_scopes_audit_log_id;

-- entity_labels has no foreign key to the graph node. A label whose entity has no node is deleted.
-- +goose StatementBegin
DO $$
DECLARE
    gone bigint;
BEGIN
    DELETE FROM public.entity_labels l
    WHERE NOT EXISTS (SELECT 1 FROM public.virtual_entities v WHERE v.entity_type = l.entity_type AND v.entity_id = l.entity_id);
    GET DIAGNOSTICS gone = ROW_COUNT;
    RAISE NOTICE 'deleted % entity labels whose entity has no node', gone;
END
$$;
-- +goose StatementEnd
-- The unique constraint uq_entity_labels_key starts with the same columns.
DROP INDEX public.ix_entity_labels_entity;

-- error_logs: the reporter is user_id, the severity is a varchar, and a column that is not
-- optional is not NULL.
DROP INDEX public.ix_error_logs_created_at;
DROP INDEX public.ix_error_logs_user;
DROP INDEX public.ix_error_logs_is_cleared;
DROP INDEX public.ix_error_logs_severity;
-- +goose StatementBegin
DO $$
DECLARE
    dropped bigint;
BEGIN
    SELECT count(*) INTO dropped FROM public.error_logs WHERE is_read IS TRUE;
    RAISE NOTICE 'dropped error_logs.is_read of % error logs marked read', dropped;
END
$$;
-- +goose StatementEnd
ALTER TABLE public.error_logs
    ALTER COLUMN severity TYPE character varying(16) USING COALESCE(severity::text, 'error'),
    ALTER COLUMN source TYPE character varying USING COALESCE(source, ''),
    ALTER COLUMN message TYPE text USING COALESCE(message, ''),
    ALTER COLUMN context_lang TYPE character varying USING COALESCE(context_lang, ''),
    ALTER COLUMN context_env TYPE jsonb USING CASE WHEN jsonb_typeof(context_env) = 'object' THEN context_env ELSE '{}'::jsonb END,
    ALTER COLUMN is_cleared TYPE boolean USING COALESCE(is_cleared, false),
    ALTER COLUMN created_at TYPE timestamp with time zone USING COALESCE(created_at, now()),
    ALTER COLUMN severity SET NOT NULL,
    ALTER COLUMN source SET NOT NULL,
    ALTER COLUMN message SET NOT NULL,
    ALTER COLUMN context_lang SET NOT NULL,
    ALTER COLUMN context_env SET DEFAULT '{}',
    ALTER COLUMN context_env SET NOT NULL,
    ALTER COLUMN is_cleared SET DEFAULT false,
    ALTER COLUMN is_cleared SET NOT NULL,
    ALTER COLUMN created_at SET NOT NULL,
    DROP COLUMN is_read;
ALTER TABLE public.error_logs DROP CONSTRAINT fk_error_logs_user_users;
ALTER TABLE public.error_logs RENAME COLUMN "user" TO user_id;
ALTER TABLE public.error_logs
    ADD CONSTRAINT fk_error_logs_user_id_users FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE RESTRICT,
    ADD CONSTRAINT ck_error_logs_severity CHECK (severity IN ('critical', 'error', 'warning', 'info', 'debug'));
DROP TYPE public.errorlog_severity;
CREATE INDEX ix_error_logs_created_at ON public.error_logs USING btree (created_at, id);
CREATE INDEX ix_error_logs_user_id ON public.error_logs USING btree (user_id, created_at, id);

-- event_logs: nothing reads it, and v2 has no event bus to write it.
-- +goose StatementBegin
DO $$
DECLARE
    n bigint;
BEGIN
    SELECT count(*) INTO n FROM public.event_logs;
    IF n > 0 THEN
        RAISE NOTICE 'dropped % event_logs rows with the table', n;
    END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE public.event_logs;

-- notification_channels: the config becomes settings and secret.
ALTER TABLE public.notification_channels RENAME COLUMN channel_type TO type;
ALTER TABLE public.notification_channels
    ADD COLUMN settings jsonb DEFAULT '{}' NOT NULL,
    ADD COLUMN secret text;

-- +goose StatementBegin
DO $$
DECLARE
    c record;
    cfg jsonb;
    st jsonb;
    hdr_public jsonb;
    hdr_secret jsonb;
    sec text;
    unknown text;
    section text;
    part jsonb;
    k text;
    v jsonb;
    m text[];
    val jsonb;
    who text;
BEGIN
    FOR c IN SELECT id, name, type, config FROM public.notification_channels ORDER BY id LOOP
        who := 'notification channel ' || c.id || ' (' || c.name || ')';
        cfg := c.config::jsonb;
        IF jsonb_typeof(cfg) <> 'object' THEN
            RAISE EXCEPTION '%: the config is not a JSON object', who;
        END IF;
        st := '{}';
        sec := NULL;

        IF c.type = 'webhook' THEN
            SELECT string_agg(key, ', ') INTO unknown FROM jsonb_object_keys(cfg) AS key
            WHERE key NOT IN ('url', 'method', 'content_type', 'headers', 'timeout', 'success_status_codes');
            IF unknown IS NOT NULL THEN
                RAISE EXCEPTION '%: unknown config key %', who, unknown;
            END IF;
            -- A JSON null is a key that is not set.
            FOREACH m SLICE 1 IN ARRAY ARRAY[['url', 'url'], ['content_type', 'content_type'], ['timeout', 'timeout_seconds'], ['success_status_codes', 'success_status_codes']] LOOP
                val := cfg -> m[1];
                IF val IS NOT NULL AND jsonb_typeof(val) <> 'null' THEN
                    st := st || jsonb_build_object(m[2], val);
                END IF;
            END LOOP;
            -- A header that may carry a credential goes to the secret, whatever its case.
            IF jsonb_typeof(cfg -> 'headers') IS NOT NULL AND jsonb_typeof(cfg -> 'headers') <> 'null' THEN
                IF jsonb_typeof(cfg -> 'headers') <> 'object' THEN
                    RAISE EXCEPTION '%: headers is not a JSON object', who;
                END IF;
                hdr_public := '{}';
                hdr_secret := '{}';
                FOR k, v IN SELECT key, value FROM jsonb_each(cfg -> 'headers') LOOP
                    IF lower(k) ~ '(auth|cookie|password|token|key|secret)' THEN
                        hdr_secret := hdr_secret || jsonb_build_object(k, v);
                    ELSE
                        hdr_public := hdr_public || jsonb_build_object(k, v);
                    END IF;
                END LOOP;
                st := st || jsonb_build_object('headers', hdr_public);
                IF hdr_secret <> '{}' THEN sec := jsonb_build_object('headers', hdr_secret)::text; END IF;
            END IF;

        ELSIF c.type = 'email' THEN
            SELECT string_agg(key, ', ') INTO unknown FROM jsonb_object_keys(cfg) AS key
            WHERE key NOT IN ('smtp', 'message', 'auth');
            IF unknown IS NOT NULL THEN
                RAISE EXCEPTION '%: unknown config key %', who, unknown;
            END IF;
            FOREACH section IN ARRAY ARRAY['smtp', 'message', 'auth'] LOOP
                part := cfg -> section;
                IF part IS NULL OR jsonb_typeof(part) = 'null' THEN
                    CONTINUE;
                END IF;
                IF jsonb_typeof(part) <> 'object' THEN
                    RAISE EXCEPTION '%: % is not a JSON object', who, section;
                END IF;
                SELECT string_agg(section || '.' || key, ', ') INTO unknown FROM jsonb_object_keys(part) AS key
                WHERE key NOT IN (
                    SELECT unnest(CASE section
                        WHEN 'smtp' THEN ARRAY['host', 'port', 'use_tls', 'timeout']
                        WHEN 'message' THEN ARRAY['from_email', 'to_emails', 'subject_template']
                        ELSE ARRAY['username', 'password'] END));
                IF unknown IS NOT NULL THEN
                    RAISE EXCEPTION '%: unknown config key %', who, unknown;
                END IF;
            END LOOP;
            FOREACH m SLICE 1 IN ARRAY ARRAY[
                ['smtp', 'host', 'smtp_host'], ['smtp', 'port', 'smtp_port'], ['smtp', 'use_tls', 'use_tls'], ['smtp', 'timeout', 'timeout_seconds'],
                ['message', 'from_email', 'from_email'], ['message', 'to_emails', 'to_emails'], ['message', 'subject_template', 'subject_template'],
                ['auth', 'username', 'username']] LOOP
                val := cfg #> ARRAY[m[1], m[2]];
                IF val IS NOT NULL AND jsonb_typeof(val) <> 'null' THEN
                    st := st || jsonb_build_object(m[3], val);
                END IF;
            END LOOP;
            val := cfg #> '{auth,password}';
            IF val IS NOT NULL AND jsonb_typeof(val) <> 'null' THEN
                sec := jsonb_build_object('password', val)::text;
            END IF;

        ELSE
            RAISE EXCEPTION '%: unknown channel type %', who, c.type;
        END IF;

        IF octet_length(st::text) > 8192 THEN
            RAISE EXCEPTION '%: the settings are % bytes, over the limit of 8192', who, octet_length(st::text);
        END IF;
        UPDATE public.notification_channels SET settings = st, secret = sec WHERE id = c.id;
    END LOOP;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE
    n bigint;
BEGIN
    SELECT count(*) INTO n FROM public.notification_channels WHERE type = 'webhook' AND config::jsonb ? 'method';
    IF n > 0 THEN
        RAISE NOTICE '% webhook channels had a method: it is dropped, the webhook always posts', n;
    END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE public.notification_channels DROP COLUMN config;
-- +goose StatementBegin
DO $$
DECLARE
    n bigint;
BEGIN
    SELECT count(*) INTO n FROM public.notification_channels c WHERE NOT EXISTS (SELECT 1 FROM public.users u WHERE u.id = c.created_by);
    IF n > 0 THEN
        RAISE NOTICE '% notification channels have a creator that is gone: created_by is set to NULL', n;
    END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE public.notification_channels ALTER COLUMN created_by DROP NOT NULL;
UPDATE public.notification_channels SET created_by = NULL
WHERE created_by IS NOT NULL AND NOT EXISTS (SELECT 1 FROM public.users u WHERE u.id = notification_channels.created_by);
ALTER TABLE public.notification_channels
    ALTER COLUMN enabled SET DEFAULT true,
    ALTER COLUMN created_at SET DEFAULT now(),
    ALTER COLUMN updated_at SET DEFAULT now(),
    ADD CONSTRAINT fk_notification_channels_created_by_users FOREIGN KEY (created_by) REFERENCES public.users(id) ON DELETE SET NULL,
    ADD CONSTRAINT ck_notification_channels_settings_object CHECK (jsonb_typeof(settings) = 'object'),
    ADD CONSTRAINT ck_notification_channels_settings_size CHECK (octet_length(settings::text) <= 8192);
DROP INDEX public.ix_notification_channels_enabled;
CREATE INDEX ix_notification_channels_created_at ON public.notification_channels USING btree (created_at, id);
CREATE INDEX ix_notification_channels_settings ON public.notification_channels USING gin (settings jsonb_path_ops);

-- notification_rules: the channel is a foreign key, and a rule of a channel that is gone (never
-- sent) is deleted.
-- +goose StatementBegin
DO $$
DECLARE
    orphaned uuid[];
BEGIN
    SELECT array_agg(r.id ORDER BY r.id) INTO orphaned
    FROM public.notification_rules r
    WHERE NOT EXISTS (SELECT 1 FROM public.notification_channels c WHERE c.id = r.channel_id);
    IF orphaned IS NOT NULL THEN
        -- The shares and the roles of the entity go with its node, and so do their nodes and labels.
        DELETE FROM public.entity_labels l
        WHERE (l.entity_type = 'role' AND l.entity_id IN (
                SELECT r.id FROM public.roles r WHERE r.scope_type = 'notification_rule' AND r.scope_id = ANY (orphaned)))
           OR (l.entity_type = 'entity_share' AND l.entity_id IN (
                SELECT s.id FROM public.entity_shares s
                WHERE (s.target_entity_type = 'notification_rule' AND s.target_entity_id = ANY (orphaned))
                   OR (s.recipient_entity_type = 'notification_rule' AND s.recipient_entity_id = ANY (orphaned))));
        DELETE FROM public.virtual_entities v
        WHERE (v.entity_type = 'entity_share' AND v.entity_id IN (
                SELECT s.id FROM public.entity_shares s
                WHERE (s.target_entity_type = 'notification_rule' AND s.target_entity_id = ANY (orphaned))
                   OR (s.recipient_entity_type = 'notification_rule' AND s.recipient_entity_id = ANY (orphaned))))
           OR (v.entity_type = 'role' AND v.entity_id IN (
                SELECT r.id FROM public.roles r WHERE r.scope_type = 'notification_rule' AND r.scope_id = ANY (orphaned)))
           OR (v.entity_type = 'notification_rule' AND v.entity_id = ANY (orphaned));
        DELETE FROM public.entity_labels l
        WHERE l.entity_type = 'notification_rule' AND l.entity_id = ANY (orphaned);
        DELETE FROM public.notification_rules WHERE id = ANY (orphaned);
        RAISE NOTICE 'deleted % notification rules whose channel is gone: %', cardinality(orphaned), orphaned;
    END IF;
END
$$;
-- +goose StatementEnd
-- +goose StatementBegin
DO $$
DECLARE
    n bigint;
BEGIN
    SELECT count(*) INTO n FROM public.notification_rules c WHERE NOT EXISTS (SELECT 1 FROM public.users u WHERE u.id = c.created_by);
    IF n > 0 THEN
        RAISE NOTICE '% notification rules have a creator that is gone: created_by is set to NULL', n;
    END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE public.notification_rules ALTER COLUMN created_by DROP NOT NULL;
UPDATE public.notification_rules SET created_by = NULL
WHERE created_by IS NOT NULL AND NOT EXISTS (SELECT 1 FROM public.users u WHERE u.id = notification_rules.created_by);
ALTER TABLE public.notification_rules
    ADD COLUMN delivered_until timestamp with time zone DEFAULT now() NOT NULL,
    ALTER COLUMN enabled SET DEFAULT true,
    ALTER COLUMN created_at SET DEFAULT now(),
    ALTER COLUMN updated_at SET DEFAULT now(),
    ADD CONSTRAINT fk_notification_rules_channel_id_notification_channels FOREIGN KEY (channel_id) REFERENCES public.notification_channels(id) ON DELETE RESTRICT,
    ADD CONSTRAINT fk_notification_rules_created_by_users FOREIGN KEY (created_by) REFERENCES public.users(id) ON DELETE SET NULL;
DROP INDEX public.ix_notification_rules_enabled;
DROP INDEX public.ix_notification_rules_rule_type;
CREATE INDEX ix_notification_rules_created_at ON public.notification_rules USING btree (created_at, id);
CREATE INDEX ix_notification_rules_channel_id ON public.notification_rules USING btree (channel_id);
CREATE INDEX ix_notification_rules_rule_type ON public.notification_rules USING btree (rule_type) WHERE enabled;

CREATE TABLE public.notification_deliveries (
    rule_id uuid NOT NULL,
    history_id uuid NOT NULL,
    history_created_at timestamp with time zone NOT NULL,
    target_type character varying(64) NOT NULL,
    target_id uuid NOT NULL,
    status character varying(16) DEFAULT 'pending' NOT NULL,
    attempts integer DEFAULT 0 NOT NULL,
    next_attempt_at timestamp with time zone,
    error_message text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_notification_deliveries PRIMARY KEY (rule_id, history_id),
    CONSTRAINT fk_notification_deliveries_rule_id_notification_rules FOREIGN KEY (rule_id) REFERENCES public.notification_rules(id) ON DELETE CASCADE,
    CONSTRAINT ck_notification_deliveries_status CHECK (status IN ('pending', 'succeeded', 'failed'))
);
CREATE INDEX ix_notification_deliveries_pending ON public.notification_deliveries USING btree (next_attempt_at) WHERE status = 'pending';
CREATE INDEX ix_notification_deliveries_rule_created_at ON public.notification_deliveries USING btree (rule_id, created_at DESC);

-- retention_policies: reconcile_history is transition_history, and runtime_observations is new.
-- +goose StatementBegin
DO $$
DECLARE
    bad text;
BEGIN
    SELECT string_agg(p.category, ', ' ORDER BY p.category) INTO bad
    FROM public.retention_policies p
    WHERE p.category NOT IN ('logs', 'login', 'reconcile_history', 'roles_invitations', 'deployments', 'sessions', 'usage_records', 'usage_buckets', 'projects');
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'retention policies with an unknown category: %', bad;
    END IF;

    SELECT string_agg(p.category, ', ' ORDER BY p.category) INTO bad
    FROM public.retention_policies p
    WHERE p.retention_period < interval '1 day' OR (extract(epoch FROM p.retention_period))::numeric % 86400 <> 0;
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'retention policies whose period is shorter than one day or not in whole days: %', bad;
    END IF;
END
$$;
-- +goose StatementEnd
UPDATE public.retention_policies SET category = 'transition_history' WHERE category = 'reconcile_history';
INSERT INTO public.retention_policies (id, category, retention_period, enabled)
VALUES ('b1e5f4a0-000a-4c10-8a01-00000000000a', 'runtime_observations', interval '90 days', false)
ON CONFLICT ON CONSTRAINT uq_retention_policies_category DO NOTHING;

-- The policy is created in the global scope: its node owns and governs itself, and the global node owns and governs it.
INSERT INTO public.virtual_entities (entity_type, entity_id)
VALUES ('retention_policy', 'b1e5f4a0-000a-4c10-8a01-00000000000a')
ON CONFLICT (entity_type, entity_id) DO NOTHING;
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT v.id, v.id, false
FROM public.virtual_entities v
WHERE v.entity_type = 'retention_policy' AND v.entity_id = 'b1e5f4a0-000a-4c10-8a01-00000000000a'
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;
INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT v.id, v.id, NULL
FROM public.virtual_entities v
WHERE v.entity_type = 'retention_policy' AND v.entity_id = 'b1e5f4a0-000a-4c10-8a01-00000000000a'
ON CONFLICT DO NOTHING;
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT g.id, v.id, false
FROM public.virtual_entities v
JOIN public.global_entities ge ON ge.name = 'global'
JOIN public.virtual_entities g ON g.entity_type = 'global' AND g.entity_id = ge.id
WHERE v.entity_type = 'retention_policy' AND v.entity_id = 'b1e5f4a0-000a-4c10-8a01-00000000000a'
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;
INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT v.id, g.id, NULL
FROM public.virtual_entities v
JOIN public.global_entities ge ON ge.name = 'global'
JOIN public.virtual_entities g ON g.entity_type = 'global' AND g.entity_id = ge.id
WHERE v.entity_type = 'retention_policy' AND v.entity_id = 'b1e5f4a0-000a-4c10-8a01-00000000000a'
ON CONFLICT DO NOTHING;
ALTER TABLE public.retention_policies
    ADD CONSTRAINT ck_retention_policies_retention_period CHECK (retention_period >= interval '1 day');
CREATE INDEX ix_retention_policies_created_at ON public.retention_policies USING btree (created_at, id);
