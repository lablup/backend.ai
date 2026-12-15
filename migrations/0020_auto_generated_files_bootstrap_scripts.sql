-- The auto-generated files lose the organization relation table, which nothing writes. The bootstrap
-- script belongs to a user.

-- +goose Up

-- +goose StatementBegin
DO $$
DECLARE
    relations bigint;
    foreign_scripts bigint;
    removed bigint;
BEGIN
    SELECT count(*) INTO relations FROM public.organization_auto_generated_file_relations;
    IF relations > 0 THEN
        RAISE EXCEPTION 'organization_auto_generated_file_relations has % rows: nothing in main writes them, so move them by hand before the upgrade', relations;
    END IF;

    SELECT count(*) INTO foreign_scripts FROM public.bootstrap_scripts WHERE entity_type <> 'user';
    IF foreign_scripts > 0 THEN
        RAISE EXCEPTION '% bootstrap scripts belong to an entity other than a user', foreign_scripts;
    END IF;

    DELETE FROM public.bootstrap_scripts s WHERE NOT EXISTS (SELECT 1 FROM public.users u WHERE u.id = s.entity_id);
    GET DIAGNOSTICS removed = ROW_COUNT;
    IF removed > 0 THEN
        RAISE NOTICE 'deleted % bootstrap scripts of users that do not exist', removed;
    END IF;

    DELETE FROM public.bootstrap_scripts WHERE deleted_at IS NOT NULL;
    GET DIAGNOSTICS removed = ROW_COUNT;
    IF removed > 0 THEN
        RAISE NOTICE 'deleted % bootstrap scripts that were soft deleted', removed;
    END IF;
END
$$;
-- +goose StatementEnd

DROP TABLE public.organization_auto_generated_file_relations;

ALTER TABLE public.auto_generated_files
    ADD CONSTRAINT ck_auto_generated_files_entity_type CHECK (entity_type IN ('domain', 'project', 'user'));
ALTER TABLE public.auto_generated_file_revisions
    ALTER COLUMN perm TYPE character varying(4);

CREATE INDEX ix_auto_generated_files_entity ON public.auto_generated_files USING btree (entity_type, entity_id, path);
CREATE INDEX ix_auto_generated_files_created_at ON public.auto_generated_files USING btree (created_at, id);
CREATE INDEX ix_auto_generated_files_updated_at ON public.auto_generated_files USING btree (updated_at, id);

ALTER TABLE public.bootstrap_scripts
    DROP COLUMN entity_type,
    DROP COLUMN deleted_at;
ALTER TABLE public.bootstrap_scripts RENAME COLUMN entity_id TO user_id;
ALTER TABLE public.bootstrap_scripts
    ADD CONSTRAINT fk_bootstrap_scripts_user_id_users FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE,
    ADD CONSTRAINT uq_bootstrap_scripts_user_id UNIQUE (user_id, id);

CREATE INDEX ix_bootstrap_scripts_user_id ON public.bootstrap_scripts USING btree (user_id, created_at, id);

-- The default script of a user is a script of that user. A default that points at the script of
-- another user cannot stay.
-- +goose StatementBegin
DO $$
DECLARE
    removed bigint;
BEGIN
    DELETE FROM public.user_default_bootstrap_scripts d
    WHERE NOT EXISTS (SELECT 1 FROM public.bootstrap_scripts s WHERE s.id = d.script_id AND s.user_id = d.user_id);
    GET DIAGNOSTICS removed = ROW_COUNT;
    IF removed > 0 THEN
        RAISE NOTICE 'deleted % default bootstrap scripts that point at the script of another user or at a deleted script', removed;
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.user_default_bootstrap_scripts
    DROP CONSTRAINT fk_user_default_bootstrap_scripts_script_id_bootstrap_scripts,
    ADD CONSTRAINT fk_user_default_bootstrap_scripts_user_script FOREIGN KEY (user_id, script_id) REFERENCES public.bootstrap_scripts(user_id, id) ON DELETE CASCADE;
