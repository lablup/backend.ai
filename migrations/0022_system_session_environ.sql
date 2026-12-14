-- The system session environ: the public scope is the global node, the state is a column, and the
-- scope is a foreign key to the node of the permission graph.

-- +goose Up

-- A row that goes takes its node, its labels and the shares and the scoped roles naming it, as the
-- Teardown of the graph does.
-- +goose StatementBegin
DO $$
DECLARE
    doomed uuid[];
    removed bigint;
BEGIN
    UPDATE public.system_session_environ SET scope_type = 'global' WHERE scope_type = 'public';

    -- v2 does not use an access key. A row of a scope that does not exist cannot stay either.
    SELECT array_agg(e.id) INTO doomed
    FROM public.system_session_environ e
    WHERE e.value_source = 'access_key'
        OR NOT EXISTS (SELECT 1 FROM public.virtual_entities ve WHERE ve.entity_type = e.scope_type AND ve.entity_id = e.scope_id);
    IF doomed IS NULL THEN
        RETURN;
    END IF;

    DELETE FROM public.entity_labels l
    WHERE (l.entity_type = 'role' AND l.entity_id IN (
            SELECT r.id FROM public.roles r WHERE r.scope_type = 'system_session_environ' AND r.scope_id = ANY (doomed)))
        OR (l.entity_type = 'entity_share' AND l.entity_id IN (
            SELECT s.id FROM public.entity_shares s
            WHERE (s.target_entity_type = 'system_session_environ' AND s.target_entity_id = ANY (doomed))
                OR (s.recipient_entity_type = 'system_session_environ' AND s.recipient_entity_id = ANY (doomed))));
    DELETE FROM public.virtual_entities ve
    WHERE ve.entity_type = 'role' AND ve.entity_id IN (
        SELECT r.id FROM public.roles r WHERE r.scope_type = 'system_session_environ' AND r.scope_id = ANY (doomed));
    DELETE FROM public.virtual_entities ve
    WHERE ve.entity_type = 'entity_share' AND ve.entity_id IN (
        SELECT s.id FROM public.entity_shares s
        WHERE (s.target_entity_type = 'system_session_environ' AND s.target_entity_id = ANY (doomed))
            OR (s.recipient_entity_type = 'system_session_environ' AND s.recipient_entity_id = ANY (doomed)));
    DELETE FROM public.virtual_entities ve WHERE ve.entity_type = 'system_session_environ' AND ve.entity_id = ANY (doomed);
    DELETE FROM public.entity_labels l WHERE l.entity_type = 'system_session_environ' AND l.entity_id = ANY (doomed);

    DELETE FROM public.system_session_environ e WHERE e.id = ANY (doomed);
    GET DIAGNOSTICS removed = ROW_COUNT;
    RAISE NOTICE 'deleted % system session environ rows of the value source access_key or of a scope that does not exist', removed;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.system_session_environ
    ADD COLUMN state character varying(32);

UPDATE public.system_session_environ SET state = CASE WHEN deleted_at IS NULL THEN 'ready' ELSE 'deleted' END;

ALTER TABLE public.system_session_environ
    ALTER COLUMN state SET NOT NULL,
    ALTER COLUMN scope_type TYPE character varying(32),
    ADD CONSTRAINT fk_system_session_environ_scope_virtual_entities FOREIGN KEY (scope_type, scope_id) REFERENCES public.virtual_entities(entity_type, entity_id) ON DELETE CASCADE,
    ADD CONSTRAINT ck_system_session_environ_scope_type CHECK (scope_type IN ('global', 'domain', 'project')),
    ADD CONSTRAINT ck_system_session_environ_state CHECK (state IN ('ready', 'deleted')),
    ADD CONSTRAINT ck_system_session_environ_deleted_at CHECK ((state = 'ready') = (deleted_at IS NULL));

CREATE INDEX ix_system_session_environ_created_at ON public.system_session_environ USING btree (created_at, id);
CREATE INDEX ix_system_session_environ_updated_at ON public.system_session_environ USING btree (updated_at, id);
CREATE INDEX ix_system_session_environ_value_source ON public.system_session_environ USING btree (value_source);
