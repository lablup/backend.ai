-- The cluster of a resource group and its node label values are only in the relation of `0094`:
-- `execution_environments.resource_group_id` and `node_pool_label` are dropped.
--
-- The migration stops when an old column and the relation disagree (docs/upgrade.md). Stop the
-- manager and the worker before it: an old one reads the dropped columns.

-- +goose Up

-- +goose StatementBegin
DO $$
DECLARE
    names text;
BEGIN
    SELECT string_agg(e.name, ', ' ORDER BY e.name) INTO names
    FROM public.execution_environments e
    JOIN public.resource_groups g ON g.id = e.resource_group_id
    WHERE g.execution_environment_id IS DISTINCT FROM e.id
        OR (e.kind <> 'fake' AND (
            e.node_label_key IS DISTINCT FROM COALESCE(NULLIF(split_part(e.node_pool_label, '=', 1), ''), 'backend.ai/node-pool')
            OR NOT EXISTS (
                SELECT 1 FROM public.resource_group_node_label_values v
                WHERE v.resource_group_id = g.id AND v.execution_environment_id = e.id
                    AND v.value = COALESCE(NULLIF(CASE WHEN strpos(e.node_pool_label, '=') > 0 THEN substr(e.node_pool_label, strpos(e.node_pool_label, '=') + 1) END, ''), 'kernel')
            )
        ));
    IF names IS NOT NULL THEN
        RAISE EXCEPTION 'execution environments whose resource group or node pool label differs from the cluster of the resource group: %. Update them with the previous version and run the migration again', names;
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.execution_environments DROP COLUMN resource_group_id;
ALTER TABLE public.execution_environments DROP COLUMN node_pool_label;
