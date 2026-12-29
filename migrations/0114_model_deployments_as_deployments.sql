-- BEP-1104: a model deployment is decided by the permission on `deployment`. Everything kept under
-- the type `model_deployment` moves to the `deployment` node of the same id: the edges of the graph
-- in both directions (they replace the ones into the deployment node), the entity shares with their caps, the labels, the fields and the audit
-- records. The bits of `model_deployment` in roles and role presets are merged into those of
-- `deployment`, and the `model_deployment` node is deleted.
--
-- It stops on a model deployment node with no deployment node, and on a recipient that holds a
-- live entity share of both types of one deployment.

-- +goose Up

-- +goose StatementBegin
DO $$
DECLARE
    total bigint;
    listed text;
    removed_edges bigint;
    changed_edges bigint;
    dropped_labels bigint;
    wider_roles bigint;
    wider_presets bigint;
BEGIN
    CREATE TEMPORARY TABLE model_nodes (id uuid PRIMARY KEY, from_node uuid NOT NULL, to_node uuid) ON COMMIT DROP;

    INSERT INTO pg_temp.model_nodes (id, from_node, to_node)
    SELECT m.entity_id, m.id, d.id
    FROM public.virtual_entities m
    LEFT JOIN public.virtual_entities d ON d.entity_type = 'deployment' AND d.entity_id = m.entity_id
    WHERE m.entity_type = 'model_deployment';

    SELECT pg_catalog.count(*), pg_catalog.string_agg(x.id::text, ', ' ORDER BY x.id) FILTER (WHERE x.n <= 20)
    INTO total, listed
    FROM (SELECT t.id, pg_catalog.row_number() OVER (ORDER BY t.id) AS n FROM pg_temp.model_nodes t WHERE t.to_node IS NULL) AS x;
    IF total > 0 THEN
        RAISE EXCEPTION 'model deployments with no deployment node in the permission graph: % rows (at most 20 listed): %', total, listed;
    END IF;

    SELECT pg_catalog.count(*), pg_catalog.string_agg(x.line, ', ' ORDER BY x.line) FILTER (WHERE x.n <= 20)
    INTO total, listed
    FROM (
        SELECT y.line, pg_catalog.row_number() OVER (ORDER BY y.line) AS n
        FROM (
            SELECT d.target_entity_id::text || ' (shares ' || d.id::text || ' and ' || m.id::text || ')' AS line
            FROM public.entity_shares d
            JOIN public.entity_shares m ON m.target_entity_id = d.target_entity_id AND m.target_entity_type = 'model_deployment'
                AND m.status IN ('pending', 'accepted')
                AND ((m.recipient_entity_type = d.recipient_entity_type AND m.recipient_entity_id = d.recipient_entity_id)
                    OR m.recipient_email = d.recipient_email)
            WHERE d.target_entity_type = 'deployment' AND d.status IN ('pending', 'accepted')
        ) AS y
    ) AS x;
    IF total > 0 THEN
        RAISE EXCEPTION 'deployments shared with one recipient both as deployment and as model_deployment: % pairs (at most 20 listed): %', total, listed;
    END IF;

    -- The edges of the model deployment node are the ones that decided, so they take the place of
    -- those of the deployment node: an edge only the deployment node holds gave nothing and goes,
    -- and one both hold with another cap keeps the values of the model deployment node.
    CREATE TEMPORARY TABLE dep_edges ON COMMIT DROP AS
    SELECT e.virtual_entity_id, t.id, x.id IS NULL AS removed,
        x.id IS NOT NULL AND (x.capped <> e.capped OR (e.capped AND (
            ARRAY(SELECT (c.permission, c.all_fields)::text FROM public.entity_membership_caps c WHERE c.membership_id = e.id ORDER BY 1)
            <> ARRAY(SELECT (c.permission, c.all_fields)::text FROM public.entity_membership_caps c WHERE c.membership_id = x.id ORDER BY 1)))) AS changed,
        NOT e.capped AS owning
    FROM pg_temp.model_nodes t
    JOIN public.entity_memberships e ON e.member_entity_id = t.to_node AND e.virtual_entity_id <> t.to_node
    LEFT JOIN public.entity_memberships x ON x.member_entity_id = t.from_node AND x.virtual_entity_id = e.virtual_entity_id;

    CREATE TEMPORARY TABLE dep_bindings ON COMMIT DROP AS
    SELECT b.scope_entity_id, t.id, x.virtual_entity_id IS NULL AS removed,
        x.virtual_entity_id IS NOT NULL AND x.permission_cap IS DISTINCT FROM b.permission_cap AS changed
    FROM pg_temp.model_nodes t
    JOIN public.scope_bindings b ON b.virtual_entity_id = t.to_node AND b.scope_entity_id <> t.to_node
    LEFT JOIN public.scope_bindings x ON x.virtual_entity_id = t.from_node AND x.scope_entity_id = b.scope_entity_id;

    SELECT (SELECT pg_catalog.count(*) FILTER (WHERE d.removed) FROM pg_temp.dep_edges d)
            + (SELECT pg_catalog.count(*) FILTER (WHERE d.removed) FROM pg_temp.dep_bindings d),
        (SELECT pg_catalog.count(*) FILTER (WHERE d.changed) FROM pg_temp.dep_edges d)
            + (SELECT pg_catalog.count(*) FILTER (WHERE d.changed) FROM pg_temp.dep_bindings d)
    INTO removed_edges, changed_edges;

    DELETE FROM public.entity_memberships e USING pg_temp.model_nodes t
    WHERE e.member_entity_id = t.to_node AND e.virtual_entity_id <> t.to_node;
    DELETE FROM public.scope_bindings b USING pg_temp.model_nodes t
    WHERE b.virtual_entity_id = t.to_node AND b.scope_entity_id <> t.to_node;

    UPDATE public.entity_memberships e SET member_entity_id = t.to_node
    FROM pg_temp.model_nodes t
    WHERE e.member_entity_id = t.from_node AND e.virtual_entity_id NOT IN (t.from_node, t.to_node);

    UPDATE public.entity_memberships e SET virtual_entity_id = t.to_node
    FROM pg_temp.model_nodes t
    WHERE e.virtual_entity_id = t.from_node AND e.member_entity_id <> t.from_node
        AND NOT EXISTS (SELECT 1 FROM public.entity_memberships x
            WHERE x.virtual_entity_id = t.to_node AND x.member_entity_id = e.member_entity_id);

    INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap, created_at)
    SELECT t.to_node, b.scope_entity_id, b.permission_cap, b.created_at
    FROM pg_temp.model_nodes t
    JOIN public.scope_bindings b ON b.virtual_entity_id = t.from_node AND b.scope_entity_id NOT IN (t.from_node, t.to_node);

    INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap, created_at)
    SELECT b.virtual_entity_id, t.to_node, b.permission_cap, b.created_at
    FROM pg_temp.model_nodes t
    JOIN public.scope_bindings b ON b.scope_entity_id = t.from_node AND b.virtual_entity_id <> t.from_node
    ON CONFLICT (virtual_entity_id, scope_entity_id) DO NOTHING;

    -- The deployments that lose every owning scope.
    SELECT pg_catalog.count(*), pg_catalog.string_agg(x.id::text, ', ' ORDER BY x.id) FILTER (WHERE x.n <= 20)
    INTO total, listed
    FROM (
        SELECT t.id, pg_catalog.row_number() OVER (ORDER BY t.id) AS n
        FROM pg_temp.model_nodes t
        WHERE EXISTS (SELECT 1 FROM pg_temp.dep_edges d WHERE d.id = t.id AND d.owning)
            AND NOT EXISTS (SELECT 1 FROM public.entity_memberships e
                WHERE e.member_entity_id = t.to_node AND e.virtual_entity_id <> t.to_node AND NOT e.capped)
    ) AS x;
    IF total > 0 THEN
        RAISE NOTICE 'model deployments left with no owning scope: % rows (at most 20 listed): %', total, listed;
    END IF;

    -- A share keeps its id.
    UPDATE public.entity_shares SET target_entity_type = 'deployment' WHERE target_entity_type = 'model_deployment';

    DELETE FROM public.entity_labels d USING public.entity_labels m
    WHERE d.entity_type = 'deployment' AND m.entity_type = 'model_deployment' AND d.entity_id = m.entity_id AND d.key = m.key;
    GET DIAGNOSTICS dropped_labels = ROW_COUNT;
    UPDATE public.entity_labels SET entity_type = 'deployment' WHERE entity_type = 'model_deployment';

    DELETE FROM public.entity_fields m USING public.entity_fields d
    WHERE m.entity_type = 'model_deployment' AND d.entity_type = 'deployment' AND m.entity_id = d.entity_id
        AND m.field_type = d.field_type AND m.field_id = d.field_id;
    UPDATE public.entity_fields SET entity_type = 'deployment' WHERE entity_type = 'model_deployment';

    UPDATE public.audit_logs SET entity_type = 'deployment' WHERE entity_type = 'model_deployment';
    DELETE FROM public.audit_log_scopes m USING public.audit_log_scopes d
    WHERE m.scope_type = 'model_deployment' AND d.scope_type = 'deployment' AND m.audit_log_id = d.audit_log_id AND m.scope_id = d.scope_id;
    UPDATE public.audit_log_scopes SET scope_type = 'deployment' WHERE scope_type = 'model_deployment';

    -- A role is wider when the two types do not hold the same bits with the same fields.
    CREATE TEMPORARY TABLE role_bits ON COMMIT DROP AS
    SELECT p.role_id, p.entity_type, p.permission, p.all_fields,
        CASE WHEN p.all_fields THEN '{}'::text[]
            ELSE ARRAY(SELECT f.path FROM public.permission_fields f WHERE f.permission_id = p.id ORDER BY f.path) END AS paths
    FROM public.permissions p
    WHERE p.entity_type IN ('deployment', 'model_deployment');

    CREATE TEMPORARY TABLE wider ON COMMIT DROP AS
    SELECT x.role_id FROM (
        SELECT role_id, permission, all_fields, paths FROM pg_temp.role_bits WHERE entity_type = 'deployment'
        EXCEPT SELECT role_id, permission, all_fields, paths FROM pg_temp.role_bits WHERE entity_type = 'model_deployment'
    ) AS x
    UNION
    SELECT y.role_id FROM (
        SELECT role_id, permission, all_fields, paths FROM pg_temp.role_bits WHERE entity_type = 'model_deployment'
        EXCEPT SELECT role_id, permission, all_fields, paths FROM pg_temp.role_bits WHERE entity_type = 'deployment'
    ) AS y;
    SELECT pg_catalog.count(*) INTO wider_roles FROM pg_temp.wider;

    UPDATE public.roles SET updated_at = now()
    WHERE id IN (SELECT role_id FROM pg_temp.wider UNION SELECT role_id FROM pg_temp.role_bits WHERE entity_type = 'model_deployment');

    UPDATE public.permissions d SET all_fields = true
    FROM public.permissions m
    WHERE d.entity_type = 'deployment' AND m.entity_type = 'model_deployment' AND m.role_id = d.role_id
        AND m.permission = d.permission AND m.all_fields AND NOT d.all_fields;

    DELETE FROM public.permission_fields f USING public.permissions p
    WHERE f.permission_id = p.id AND p.entity_type = 'deployment' AND p.all_fields;

    INSERT INTO public.permission_fields (permission_id, path)
    SELECT d.id, f.path
    FROM public.permissions d
    JOIN public.permissions m ON m.role_id = d.role_id AND m.permission = d.permission AND m.entity_type = 'model_deployment'
    JOIN public.permission_fields f ON f.permission_id = m.id
    WHERE d.entity_type = 'deployment' AND NOT d.all_fields
    ON CONFLICT (permission_id, path) DO NOTHING;

    UPDATE public.permissions m SET entity_type = 'deployment'
    WHERE m.entity_type = 'model_deployment' AND NOT EXISTS (
        SELECT 1 FROM public.permissions d WHERE d.role_id = m.role_id AND d.permission = m.permission AND d.entity_type = 'deployment');
    DELETE FROM public.permissions WHERE entity_type = 'model_deployment';

    CREATE TEMPORARY TABLE wider_preset ON COMMIT DROP AS
    SELECT x.role_preset_id FROM (
        SELECT role_preset_id, permission FROM public.role_permission_presets WHERE entity_type = 'deployment'
        EXCEPT SELECT role_preset_id, permission FROM public.role_permission_presets WHERE entity_type = 'model_deployment'
    ) AS x
    UNION
    SELECT y.role_preset_id FROM (
        SELECT role_preset_id, permission FROM public.role_permission_presets WHERE entity_type = 'model_deployment'
        EXCEPT SELECT role_preset_id, permission FROM public.role_permission_presets WHERE entity_type = 'deployment'
    ) AS y;
    SELECT pg_catalog.count(*) INTO wider_presets FROM pg_temp.wider_preset;

    UPDATE public.role_presets SET updated_at = now()
    WHERE id IN (SELECT role_preset_id FROM pg_temp.wider_preset
        UNION SELECT role_preset_id FROM public.role_permission_presets WHERE entity_type = 'model_deployment');

    UPDATE public.role_permission_presets m SET entity_type = 'deployment'
    WHERE m.entity_type = 'model_deployment' AND NOT EXISTS (
        SELECT 1 FROM public.role_permission_presets d
        WHERE d.role_preset_id = m.role_preset_id AND d.permission = m.permission AND d.entity_type = 'deployment');
    DELETE FROM public.role_permission_presets WHERE entity_type = 'model_deployment';

    DELETE FROM public.virtual_entities v USING pg_temp.model_nodes t WHERE v.id = t.from_node;

    SELECT pg_catalog.count(*) INTO total FROM pg_temp.model_nodes;
    RAISE NOTICE 'moved % model deployment nodes to their deployment nodes', total;
    RAISE NOTICE '% roles and % role presets become wider by the merge of the deployment and model_deployment permissions', wider_roles, wider_presets;
    RAISE NOTICE 'removed % and changed % edges of deployment nodes by those of their model deployment nodes', removed_edges, changed_edges;
    RAISE NOTICE 'dropped % deployment labels whose key the model deployment holds too', dropped_labels;
END
$$;
-- +goose StatementEnd
