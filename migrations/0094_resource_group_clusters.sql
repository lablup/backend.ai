-- A resource group belongs to one cluster (execution environment) and selects nodes of it by the
-- values of one label key, which the cluster holds (NULL for a kind without node labels, `fake`).
-- The values are a child table, so that the database refuses one value of one cluster in two
-- groups. The old columns `execution_environments.resource_group_id` and `node_pool_label` stay and
-- are written together with the new ones. A label is split as the worker does: at the first `=`, and
-- an empty side is the default of the Kubernetes runtime.
--
-- The migration stops when a resource group has more than one execution environment
-- (docs/upgrade.md). Stop the manager before it: an old one does not write the new relation.

-- +goose Up

-- +goose StatementBegin
DO $$
DECLARE
    names text;
BEGIN
    SELECT string_agg(g.name, ', ' ORDER BY g.name) INTO names
    FROM public.resource_groups g
    WHERE (SELECT count(*) FROM public.execution_environments e WHERE e.resource_group_id = g.id) > 1;
    IF names IS NOT NULL THEN
        RAISE EXCEPTION 'resource groups with more than one execution environment: %. Split them with the previous version and run the migration again', names;
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.execution_environments ADD COLUMN node_label_key text;
ALTER TABLE public.execution_environments ADD CONSTRAINT ck_execution_environments_node_label_key CHECK (node_label_key IS NULL OR node_label_key <> '');

ALTER TABLE public.resource_groups ADD COLUMN execution_environment_id uuid;
ALTER TABLE public.resource_groups ADD CONSTRAINT fk_resource_groups_execution_environment_id_execution_environments FOREIGN KEY (execution_environment_id) REFERENCES public.execution_environments(id);
ALTER TABLE public.resource_groups ADD CONSTRAINT uq_resource_groups_id_execution_environment_id UNIQUE (id, execution_environment_id);
CREATE INDEX ix_resource_groups_execution_environment_id ON public.resource_groups USING btree (execution_environment_id);

CREATE TABLE public.resource_group_node_label_values (
    resource_group_id uuid NOT NULL,
    execution_environment_id uuid NOT NULL,
    value text NOT NULL,
    position integer NOT NULL,
    CONSTRAINT pk_resource_group_node_label_values PRIMARY KEY (resource_group_id, position),
    CONSTRAINT uq_resource_group_node_label_values_environment_value UNIQUE (execution_environment_id, value),
    CONSTRAINT fk_resource_group_node_label_values_resource_group FOREIGN KEY (resource_group_id, execution_environment_id) REFERENCES public.resource_groups(id, execution_environment_id),
    CONSTRAINT ck_resource_group_node_label_values_value CHECK (value <> '')
);

UPDATE public.execution_environments
SET node_label_key = COALESCE(NULLIF(split_part(node_pool_label, '=', 1), ''), 'backend.ai/node-pool')
WHERE kind <> 'fake';

UPDATE public.resource_groups g
SET execution_environment_id = e.id
FROM public.execution_environments e
WHERE e.resource_group_id = g.id;

INSERT INTO public.resource_group_node_label_values (resource_group_id, execution_environment_id, value, position)
SELECT e.resource_group_id, e.id,
    COALESCE(NULLIF(CASE WHEN strpos(e.node_pool_label, '=') > 0 THEN substr(e.node_pool_label, strpos(e.node_pool_label, '=') + 1) END, ''), 'kernel'),
    1
FROM public.execution_environments e
WHERE e.kind <> 'fake';
