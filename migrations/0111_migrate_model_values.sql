-- BEP-1104: every model deployment that is not migrated (a deployment with no owner and no
-- model_deployments row that has a revision with a runtime variant, a model folder or a model
-- definition) becomes a model deployment. It writes what internal/store/common/modelmigration
-- writes: the model deployment and its model revisions, `managed_by`, its place in the permission
-- graph and its entity shares. The old columns of deployment_revisions stay.
--
-- model_definition_resolved marks a model definition that is stored in its complete form, as main
-- stored it, so the default of the runtime variant is not put under it and the file of the model
-- folder is not read for it. A model revision that was migrated before takes the mark when it holds
-- the complete definition of its deployment revision, which has no override; nothing else of a
-- model deployment that was migrated before changes.
--
-- It stops on a deployment to migrate that has no node in the permission graph.

-- +goose Up

ALTER TABLE public.model_revisions ADD COLUMN model_definition_resolved boolean DEFAULT false NOT NULL;

-- +goose StatementBegin
DO $$
DECLARE
    total bigint;
    listed text;
    revisions bigint;
    dropped bigint;
    marked bigint;
BEGIN
    -- The model revisions migrated before this column existed.
    UPDATE public.model_revisions r SET model_definition_resolved = true
    FROM public.deployment_revisions v
    WHERE v.id = r.deployment_revision_id
        AND NOT r.model_definition_resolved
        AND v.model_definition_override IS NULL
        AND pg_catalog.jsonb_typeof(v.model_definition) <> 'null'
        AND r.model_definition_override = v.model_definition;
    GET DIAGNOSTICS marked = ROW_COUNT;

    CREATE TEMPORARY TABLE model_moves (id uuid PRIMARY KEY, from_node uuid, to_node uuid) ON COMMIT DROP;

    INSERT INTO pg_temp.model_moves (id)
    SELECT d.id FROM public.deployments d
    WHERE d.managed_by IS NULL
        AND NOT EXISTS (SELECT 1 FROM public.model_deployments m WHERE m.id = d.id)
        AND EXISTS (
            SELECT 1 FROM public.deployment_revisions v
            WHERE v.deployment_id = d.id
                AND (v.runtime_variant_id IS NOT NULL OR v.model_vfolder_id IS NOT NULL OR v.model_definition IS NOT NULL));

    UPDATE pg_temp.model_moves t SET from_node = v.id
    FROM public.virtual_entities v
    WHERE v.entity_type = 'deployment' AND v.entity_id = t.id;

    SELECT pg_catalog.count(*), pg_catalog.string_agg(x.id::text, ', ' ORDER BY x.id) FILTER (WHERE x.n <= 20)
    INTO total, listed
    FROM (SELECT t.id, pg_catalog.row_number() OVER (ORDER BY t.id) AS n FROM pg_temp.model_moves t WHERE t.from_node IS NULL) AS x;
    IF total > 0 THEN
        RAISE EXCEPTION 'model deployments with no node in the permission graph: % rows (at most 20 listed): %', total, listed;
    END IF;

    INSERT INTO public.model_deployments (id, created_at)
    SELECT d.id, d.created_at FROM public.deployments d JOIN pg_temp.model_moves t ON t.id = d.id;

    INSERT INTO public.model_revisions (model_deployment_id, revision_number, deployment_revision_id, image_id, cluster_mode,
        cluster_size, resource_opts, environ, model_vfolder_id, model_mount_destination, model_mount_subpath,
        model_mount_permission, runtime_variant_id, model_definition_path, model_definition_override,
        model_definition_resolved, revision_preset_id, device_model_id, recipe_revision_id, recipe_configuration_id,
        recipe_changed_fields, cuda_devices, created_at)
    SELECT v.deployment_id, v.revision_number, v.id, v.image_id, v.cluster_mode,
        v.cluster_size, v.resource_opts, v.environ, v.model_vfolder_id, v.model_mount_destination, v.model_mount_subpath,
        v.model_mount_permission, v.runtime_variant_id, v.model_definition_path,
        COALESCE(v.model_definition_override, v.model_definition),
        v.model_definition_override IS NULL AND COALESCE(pg_catalog.jsonb_typeof(v.model_definition) <> 'null', false),
        v.revision_preset_id, v.device_model_id, v.recipe_revision_id, v.recipe_configuration_id,
        v.recipe_changed_fields, v.cuda_devices, v.created_at
    FROM public.deployment_revisions v
    JOIN pg_temp.model_moves t ON t.id = v.deployment_id;
    GET DIAGNOSTICS revisions = ROW_COUNT;

    INSERT INTO public.model_revision_resource_slots (model_revision_id, resource_slot_type_id, quantity)
    SELECT r.id, s.resource_slot_type_id, s.quantity
    FROM public.deployment_revision_resource_slots s
    JOIN public.model_revisions r ON r.deployment_revision_id = s.deployment_revision_id
    JOIN pg_temp.model_moves t ON t.id = r.model_deployment_id;

    -- The id is kept: it gives the order of the mounts.
    INSERT INTO public.model_revision_mounts (id, model_revision_id, vfolder_id, mount_destination, mount_permission, subpath)
    SELECT m.id, r.id, m.vfolder_id, m.mount_destination, m.mount_permission, m.subpath
    FROM public.deployment_revision_mounts m
    JOIN public.model_revisions r ON r.deployment_revision_id = m.deployment_revision_id
    JOIN pg_temp.model_moves t ON t.id = r.model_deployment_id;

    INSERT INTO public.model_revision_preset_values (id, model_revision_id, runtime_variant_preset_id, preset_target, value_type, key, value)
    SELECT p.id, r.id, p.runtime_variant_preset_id, p.preset_target, p.value_type, p.key, p.value
    FROM public.deployment_revision_runtime_variant_preset_values p
    JOIN public.model_revisions r ON r.deployment_revision_id = p.deployment_revision_id
    JOIN pg_temp.model_moves t ON t.id = r.model_deployment_id;

    UPDATE public.deployments d SET managed_by = 'model_deployment'
    FROM pg_temp.model_moves t WHERE d.id = t.id;

    -- The model deployment takes the place of the deployment in the permission graph: its node,
    -- which owns and governs itself, the scopes that own or share it with their caps, and the
    -- scopes that govern it.
    WITH added AS (
        INSERT INTO public.virtual_entities (entity_type, entity_id)
        SELECT 'model_deployment', t.id FROM pg_temp.model_moves t
        ON CONFLICT (entity_type, entity_id) DO NOTHING
        RETURNING id
    ),
    own AS (
        INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
        SELECT a.id, a.id, false FROM added a
        ON CONFLICT DO NOTHING
    )
    INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
    SELECT a.id, a.id, NULL FROM added a
    ON CONFLICT DO NOTHING;

    UPDATE pg_temp.model_moves t SET to_node = v.id
    FROM public.virtual_entities v
    WHERE v.entity_type = 'model_deployment' AND v.entity_id = t.id;

    INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped, source_auth_provider_id)
    SELECT m.virtual_entity_id, t.to_node, m.capped, m.source_auth_provider_id
    FROM pg_temp.model_moves t
    JOIN public.entity_memberships m ON m.member_entity_id = t.from_node AND m.virtual_entity_id <> t.from_node
    ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

    INSERT INTO public.entity_membership_caps (membership_id, permission, all_fields)
    SELECT n.id, c.permission, c.all_fields
    FROM pg_temp.model_moves t
    JOIN public.entity_memberships s ON s.member_entity_id = t.from_node AND s.virtual_entity_id <> t.from_node
    JOIN public.entity_memberships n ON n.virtual_entity_id = s.virtual_entity_id AND n.member_entity_id = t.to_node
    JOIN public.entity_membership_caps c ON c.membership_id = s.id
    ON CONFLICT (membership_id, permission) DO NOTHING;

    INSERT INTO public.entity_membership_fields (cap_id, path)
    SELECT nc.id, f.path
    FROM pg_temp.model_moves t
    JOIN public.entity_memberships s ON s.member_entity_id = t.from_node AND s.virtual_entity_id <> t.from_node
    JOIN public.entity_memberships n ON n.virtual_entity_id = s.virtual_entity_id AND n.member_entity_id = t.to_node
    JOIN public.entity_membership_caps c ON c.membership_id = s.id
    JOIN public.entity_membership_caps nc ON nc.membership_id = n.id AND nc.permission = c.permission
    JOIN public.entity_membership_fields f ON f.cap_id = c.id
    ON CONFLICT (cap_id, path) DO NOTHING;

    INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
    SELECT t.to_node, b.scope_entity_id, b.permission_cap
    FROM pg_temp.model_moves t
    JOIN public.scope_bindings b ON b.virtual_entity_id = t.from_node AND b.scope_entity_id <> t.from_node
    ON CONFLICT (virtual_entity_id, scope_entity_id) DO NOTHING;

    -- The shares of the deployment, whatever their status, are shares of the model deployment from
    -- now on. They keep their id, and what they give in the graph moves with them.
    UPDATE public.entity_shares s SET target_entity_type = 'model_deployment'
    FROM pg_temp.model_moves t
    WHERE s.target_entity_type = 'deployment' AND s.target_entity_id = t.id;

    UPDATE public.entity_memberships m SET virtual_entity_id = t.to_node
    FROM pg_temp.model_moves t, public.virtual_entities share
    WHERE m.virtual_entity_id = t.from_node AND share.id = m.member_entity_id AND share.entity_type = 'entity_share';

    UPDATE public.scope_bindings b SET scope_entity_id = t.to_node
    FROM pg_temp.model_moves t, public.virtual_entities share
    WHERE b.scope_entity_id = t.from_node AND share.id = b.virtual_entity_id AND share.entity_type = 'entity_share';

    DELETE FROM public.entity_memberships m USING pg_temp.model_moves t
    WHERE m.member_entity_id = t.from_node AND m.capped;

    SELECT pg_catalog.count(*) INTO dropped
    FROM public.deployment_revisions v
    JOIN pg_temp.model_moves t ON t.id = v.deployment_id
    WHERE v.model_definition_override IS NOT NULL AND pg_catalog.jsonb_typeof(v.model_definition) <> 'null';

    SELECT pg_catalog.count(*) INTO total FROM pg_temp.model_moves;
    RAISE NOTICE 'marked the model definition of % model revisions migrated before as resolved', marked;
    RAISE NOTICE 'migrated % model deployments with % model revisions', total, revisions;
    RAISE NOTICE '% revisions have a model_definition_override and a model_definition, and the model revision takes the override only', dropped;
END
$$;
-- +goose StatementEnd
