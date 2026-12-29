-- The path of the folder of each vfolder main made, so v2 reads the folder main wrote: `relative_path`
-- is `<scope id>/<2>/<2>/<rest>` of the hex of the quota scope id and of the vfolder id
-- (`mangle_vfpath` of main). A vfolder v2 made has the runtime object of its create or clone and keeps
-- its path. A quota scope id that is not `user:<uuid>` or `project:<uuid>`, the uuid lowercase and
-- with hyphens, stops the run.

-- +goose Up

-- +goose StatementBegin
DO $$
DECLARE
    bad_count bigint;
    bad_rows text;
BEGIN
    CREATE TEMPORARY TABLE pg_temp.v1_vfolders ON COMMIT DROP AS
    SELECT v.id, v.quota_scope_id
    FROM public.vfolders v
    WHERE v.storage_volume_id IS NOT NULL
        AND v.relative_path IS NULL
        AND v.state IN ('ready', 'failed', 'deleted', 'purging')
        AND NOT EXISTS (
            SELECT 1 FROM public.runtime_objects o
            WHERE o.external_kind = 'storage_operation'
                AND o.external_id IN ('create_folder:' || v.id::text, 'clone_folder:' || v.id::text,
                    'create:' || v.id::text, 'clone:' || v.id::text));

    SELECT count(*), string_agg(format('%s (%L)', b.id, b.quota_scope_id), ', ') FILTER (WHERE b.n <= 20)
    INTO bad_count, bad_rows
    FROM (
        SELECT id, quota_scope_id, row_number() OVER (ORDER BY id) AS n
        FROM pg_temp.v1_vfolders
        WHERE quota_scope_id !~ '^(user|project):[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
    ) b;
    IF bad_count > 0 THEN
        RAISE EXCEPTION 'vfolders with a quota_scope_id that is not user:<uuid> or project:<uuid> (lowercase, with hyphens): % rows, %', bad_count, bad_rows;
    END IF;

    UPDATE public.vfolders v
    SET relative_path = replace(split_part(v.quota_scope_id, ':', 2), '-', '')
        || '/' || substr(replace(v.id::text, '-', ''), 1, 2)
        || '/' || substr(replace(v.id::text, '-', ''), 3, 2)
        || '/' || substr(replace(v.id::text, '-', ''), 5)
    FROM pg_temp.v1_vfolders t
    WHERE v.id = t.id;
END
$$;
-- +goose StatementEnd
