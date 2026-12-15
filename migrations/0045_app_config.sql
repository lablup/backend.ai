-- The allow list and the fragments of the app config refer to the definition by its id, the
-- fragments refer to their owner scope in the permission graph, and the fragment value is
-- `settings`.

-- +goose Up

-- +goose StatementBegin
DO $$
DECLARE
    bad text;
BEGIN
    SELECT string_agg(a.id::text || ' scope_type ' || a.scope_type, ', ' ORDER BY a.id) INTO bad
    FROM public.app_config_allow_list a
    WHERE a.scope_type NOT IN ('public', 'domain', 'user');
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'app config allow list items with a scope_type outside public, domain and user: %', bad;
    END IF;

    SELECT string_agg(f.id::text || ' scope_type ' || f.scope_type, ', ' ORDER BY f.id) INTO bad
    FROM public.app_config_fragments f
    WHERE f.scope_type NOT IN ('public', 'domain', 'user');
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'app config fragments with a scope_type outside public, domain and user: %', bad;
    END IF;

    SELECT string_agg(f.id::text, ', ' ORDER BY f.id) INTO bad
    FROM public.app_config_fragments f
    WHERE jsonb_typeof(f.config) IS DISTINCT FROM 'object';
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'app config fragments whose config is not a JSON object: %', bad;
    END IF;
END
$$;
-- +goose StatementEnd

-- definitions: config_name becomes name.
ALTER TABLE public.app_config_definitions RENAME COLUMN config_name TO name;
ALTER TABLE public.app_config_definitions RENAME CONSTRAINT uq_app_config_definitions_config_name TO uq_app_config_definitions_name;
CREATE INDEX ix_app_config_definitions_created_at ON public.app_config_definitions USING btree (created_at, id);

-- allow list and fragments: the definition by its id.
ALTER TABLE public.app_config_allow_list ADD COLUMN definition_id uuid;
UPDATE public.app_config_allow_list a SET definition_id = d.id FROM public.app_config_definitions d WHERE d.name = a.config_name;
ALTER TABLE public.app_config_fragments ADD COLUMN definition_id uuid;
UPDATE public.app_config_fragments f SET definition_id = d.id FROM public.app_config_definitions d WHERE d.name = f.config_name;

ALTER TABLE public.app_config_fragments
    DROP CONSTRAINT fk_app_config_fragments_config_name_scope_type,
    DROP CONSTRAINT uq_app_config_fragments_config_name_scope_type_scope_id,
    DROP COLUMN config_name;
ALTER TABLE public.app_config_allow_list
    DROP CONSTRAINT fk_app_config_allow_list_config_name_app_config_definitions,
    DROP CONSTRAINT uq_app_config_allow_list_config_name_scope_type,
    DROP COLUMN config_name;
ALTER TABLE public.app_config_fragments RENAME COLUMN config TO settings;

-- A fragment of a domain or a user that is gone is not read by anyone: it goes with its node.
-- +goose StatementBegin
DO $$
DECLARE
    orphaned uuid[];
BEGIN
    SELECT array_agg(f.id ORDER BY f.id) INTO orphaned
    FROM public.app_config_fragments f
    WHERE f.scope_type <> 'public'
      AND NOT EXISTS (SELECT 1 FROM public.virtual_entities v WHERE v.entity_type = f.scope_type AND v.entity_id = f.scope_id);
    IF orphaned IS NOT NULL THEN
        -- The shares and the roles of the entity go with its node, and so do their nodes and labels.
        DELETE FROM public.entity_labels l
        WHERE (l.entity_type = 'role' AND l.entity_id IN (
                SELECT r.id FROM public.roles r WHERE r.scope_type = 'app_config_fragment' AND r.scope_id = ANY (orphaned)))
           OR (l.entity_type = 'entity_share' AND l.entity_id IN (
                SELECT s.id FROM public.entity_shares s
                WHERE (s.target_entity_type = 'app_config_fragment' AND s.target_entity_id = ANY (orphaned))
                   OR (s.recipient_entity_type = 'app_config_fragment' AND s.recipient_entity_id = ANY (orphaned))));
        DELETE FROM public.virtual_entities v
        WHERE (v.entity_type = 'entity_share' AND v.entity_id IN (
                SELECT s.id FROM public.entity_shares s
                WHERE (s.target_entity_type = 'app_config_fragment' AND s.target_entity_id = ANY (orphaned))
                   OR (s.recipient_entity_type = 'app_config_fragment' AND s.recipient_entity_id = ANY (orphaned))))
           OR (v.entity_type = 'role' AND v.entity_id IN (
                SELECT r.id FROM public.roles r WHERE r.scope_type = 'app_config_fragment' AND r.scope_id = ANY (orphaned)))
           OR (v.entity_type = 'app_config_fragment' AND v.entity_id = ANY (orphaned));
        DELETE FROM public.entity_labels l
        WHERE l.entity_type = 'app_config_fragment' AND l.entity_id = ANY (orphaned);
        DELETE FROM public.app_config_fragments WHERE id = ANY (orphaned);
        RAISE NOTICE 'deleted % app config fragments whose owner scope is gone', cardinality(orphaned);
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.app_config_allow_list
    ALTER COLUMN definition_id SET NOT NULL,
    ALTER COLUMN scope_type TYPE character varying(32),
    ADD CONSTRAINT fk_app_config_allow_list_definition_id_app_config_definitions FOREIGN KEY (definition_id) REFERENCES public.app_config_definitions(id) ON DELETE RESTRICT,
    ADD CONSTRAINT uq_app_config_allow_list_definition_id_scope_type UNIQUE (definition_id, scope_type),
    ADD CONSTRAINT ck_app_config_allow_list_scope_type CHECK (scope_type IN ('public', 'domain', 'user'));
CREATE INDEX ix_app_config_allow_list_created_at ON public.app_config_allow_list USING btree (created_at, id);

ALTER TABLE public.app_config_fragments
    ALTER COLUMN definition_id SET NOT NULL,
    ALTER COLUMN scope_type TYPE character varying(32),
    ADD CONSTRAINT fk_app_config_fragments_definition_id_scope_type FOREIGN KEY (definition_id, scope_type) REFERENCES public.app_config_allow_list(definition_id, scope_type) ON DELETE RESTRICT,
    ADD CONSTRAINT fk_app_config_fragments_scope_virtual_entities FOREIGN KEY (scope_type, scope_id) REFERENCES public.virtual_entities(entity_type, entity_id) DEFERRABLE INITIALLY DEFERRED,
    ADD CONSTRAINT uq_app_config_fragments_definition_id_scope UNIQUE NULLS NOT DISTINCT (definition_id, scope_type, scope_id),
    ADD CONSTRAINT ck_app_config_fragments_settings_object CHECK (jsonb_typeof(settings) = 'object');
CREATE INDEX ix_app_config_fragments_scope ON public.app_config_fragments USING btree (scope_type, scope_id);
CREATE INDEX ix_app_config_fragments_created_at ON public.app_config_fragments USING btree (created_at, id);
