-- An agent of a node of a cluster with a node label key keeps the value of that label. The value
-- is NULL for an agent without one (`fake`, no execution environment, or not reported since this
-- migration). agent_label_selected tells whether an agent takes new work: an agent without a value,
-- or with a value its resource group selects in its cluster.

-- +goose Up

ALTER TABLE public.agents ADD COLUMN node_label_value text;

-- +goose StatementBegin
CREATE FUNCTION public.agent_label_selected(p_resource_group_id uuid, p_environment_id uuid, p_value text) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
    SELECT p_value IS NULL OR EXISTS (
        SELECT 1 FROM public.resource_group_node_label_values v
        WHERE v.resource_group_id = p_resource_group_id AND v.execution_environment_id = p_environment_id AND v.value = p_value
    )
$$;
-- +goose StatementEnd
