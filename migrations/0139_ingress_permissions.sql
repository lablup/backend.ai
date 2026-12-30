-- BEP-1092: the permissions on `ingress`.
--
-- The default role presets (no scope of their own) and the roles made from them: every operation
-- for `domain_admin`, `project_admin` and `user_owner`, and CREATE for `project_member`. Every
-- other role and role preset: READ and UPDATE with an UPDATE of every field of `session` or
-- `deployment`, and CREATE with a CREATE of one of the two. A role preset and a role that gain a
-- row get a new `updated_at`.
--
-- Each pending or accepted share of a session or a deployment with no cap or with UPDATE in its
-- cap gives a share of READ and UPDATE of each ingress of the target, with the recipient, the
-- expiry and the status of the share; an accepted one also gets its edge and caps on the
-- permission graph. A recipient that already has a pending or accepted share of the ingress gets
-- none. An offer past its expiry and a share of a target with no ingress give none. An ingress
-- made after this file takes no share of its target.
--
-- Stop the manager and the worker: a share or an ingress that changes while this file runs can
-- make it fail or be left out.

-- +goose Up

CREATE TEMPORARY TABLE pg_temp.ingress_default_presets ON COMMIT DROP AS
SELECT rp.id, b.bit::smallint AS bit
FROM public.role_presets AS rp
JOIN (VALUES ('domain_admin', 'domain'), ('project_admin', 'project'), ('user_owner', 'user'), ('project_member', 'project'))
    AS d(name, scope_type) ON d.name = rp.name AND d.scope_type = rp.scope_type
CROSS JOIN (VALUES (1), (2), (4), (8), (16)) AS b(bit)
WHERE rp.scope_id IS NULL AND (d.name <> 'project_member' OR b.bit = 4);

-- The shares to make. `id` is the new share.
CREATE TEMPORARY TABLE pg_temp.ingress_shares ON COMMIT DROP AS
SELECT public.uuid_generate_v7() AS id, x.*
FROM (
    SELECT DISTINCT ON (i.id, s.recipient_entity_type, s.recipient_entity_id, CASE WHEN s.recipient_entity_id IS NULL THEN s.recipient_email END)
        i.id AS ingress_id, s.sharer_user_id, s.recipient_entity_type, s.recipient_entity_id, s.recipient_email,
        s.expires_at, s.status
    FROM public.entity_shares AS s
    JOIN public.ingresses AS i ON i.entity_type = s.target_entity_type AND i.entity_id = s.target_entity_id
    WHERE s.status IN ('pending', 'accepted') AND (s.expires_at IS NULL OR s.expires_at > now())
        AND (s.permission_cap IS NULL OR s.permission_cap & 2 <> 0)
        AND NOT EXISTS (
            SELECT 1 FROM public.entity_shares AS e
            WHERE e.target_entity_type = 'ingress' AND e.target_entity_id = i.id AND e.status IN ('pending', 'accepted')
                AND e.recipient_entity_type IS NOT DISTINCT FROM s.recipient_entity_type
                AND e.recipient_entity_id IS NOT DISTINCT FROM s.recipient_entity_id
                AND (s.recipient_entity_id IS NOT NULL OR e.recipient_email = s.recipient_email))
    ORDER BY i.id, s.recipient_entity_type, s.recipient_entity_id, CASE WHEN s.recipient_entity_id IS NULL THEN s.recipient_email END,
        s.status, s.expires_at DESC NULLS FIRST
) AS x;

-- +goose StatementBegin
DO $$
DECLARE
    preset_rows bigint;
    role_rows bigint;
    share_rows bigint;
    unmoved bigint;
BEGIN
    WITH wanted AS (
        SELECT id AS role_preset_id, bit FROM pg_temp.ingress_default_presets
        UNION
        SELECT x.role_preset_id, b.bit::smallint
        FROM public.role_permission_presets AS x
        JOIN (VALUES (2, 1), (2, 2), (4, 4)) AS b(held, bit) ON b.held = x.permission
        WHERE x.entity_type IN ('session', 'deployment')
            AND x.role_preset_id NOT IN (SELECT id FROM pg_temp.ingress_default_presets)
    ),
    added AS (
        INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission)
        SELECT role_preset_id, 'ingress', bit FROM wanted
        ON CONFLICT (role_preset_id, entity_type, permission) DO NOTHING
        RETURNING role_preset_id
    ),
    touched AS (
        UPDATE public.role_presets SET updated_at = now() WHERE id IN (SELECT role_preset_id FROM added)
    )
    SELECT pg_catalog.count(*) INTO preset_rows FROM added;

    WITH wanted AS (
        SELECT r.id AS role_id, d.bit
        FROM public.roles AS r
        JOIN pg_temp.ingress_default_presets AS d ON d.id = r.role_preset_id
        UNION
        SELECT p.role_id, b.bit::smallint
        FROM public.permissions AS p
        JOIN public.roles AS r ON r.id = p.role_id
        JOIN (VALUES (2, 1), (2, 2), (4, 4)) AS b(held, bit) ON b.held = p.permission
        WHERE p.entity_type IN ('session', 'deployment') AND p.all_fields
            AND (r.role_preset_id IS NULL OR r.role_preset_id NOT IN (SELECT id FROM pg_temp.ingress_default_presets))
    ),
    added AS (
        INSERT INTO public.permissions (role_id, entity_type, permission, all_fields)
        SELECT role_id, 'ingress', bit, true FROM wanted
        ON CONFLICT (role_id, entity_type, permission) DO NOTHING
        RETURNING role_id
    ),
    touched AS (
        UPDATE public.roles SET updated_at = now() WHERE id IN (SELECT role_id FROM added)
    )
    SELECT pg_catalog.count(*) INTO role_rows FROM added;

    INSERT INTO public.entity_shares (id, sharer_user_id, recipient_entity_type, recipient_entity_id, recipient_email,
        target_entity_type, target_entity_id, permission_cap, expires_at, status)
    SELECT id, sharer_user_id, recipient_entity_type, recipient_entity_id, recipient_email,
        'ingress', ingress_id, 3, expires_at, status
    FROM pg_temp.ingress_shares;
    GET DIAGNOSTICS share_rows = ROW_COUNT;

    SELECT pg_catalog.count(*) INTO unmoved
    FROM public.entity_shares AS s
    WHERE s.target_entity_type IN ('session', 'deployment')
        AND s.status IN ('pending', 'accepted') AND (s.expires_at IS NULL OR s.expires_at > now())
        AND (s.permission_cap IS NULL OR s.permission_cap & 2 <> 0)
        AND NOT EXISTS (SELECT 1 FROM public.ingresses AS i WHERE i.entity_type = s.target_entity_type AND i.entity_id = s.target_entity_id);

    IF preset_rows + role_rows + share_rows + unmoved > 0 THEN
        RAISE NOTICE 'added ingress: % role preset permissions, % role permissions, % entity shares; % shares of a target with no ingress were not moved', preset_rows, role_rows, share_rows, unmoved;
    END IF;
END
$$;
-- +goose StatementEnd

-- The node of each share, which owns and governs itself, and its ingress, which owns and governs
-- it, as an offer makes them.
INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'entity_share', id FROM pg_temp.ingress_shares;

CREATE TEMPORARY TABLE pg_temp.ingress_share_holders ON COMMIT DROP AS
SELECT n.id AS node, h.id AS holder
FROM pg_temp.ingress_shares AS t
JOIN public.virtual_entities AS n ON n.entity_type = 'entity_share' AND n.entity_id = t.id
JOIN public.virtual_entities AS h
    ON (h.entity_type = 'entity_share' AND h.entity_id = t.id) OR (h.entity_type = 'ingress' AND h.entity_id = t.ingress_id);

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT holder, node, false FROM pg_temp.ingress_share_holders;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT node, holder, NULL FROM pg_temp.ingress_share_holders;

-- What accepting a share adds: the ingress is lent to the project of a project recipient and to
-- the personal project of a user recipient. An ingress the project owns stays as it is.
CREATE TEMPORARY TABLE pg_temp.ingress_lends ON COMMIT DROP AS
SELECT DISTINCT scope.id AS scope_node, n.id AS ingress_node
FROM pg_temp.ingress_shares AS t
LEFT JOIN public.projects AS p
    ON t.recipient_entity_type = 'user' AND p.creator_id = t.recipient_entity_id AND p.type = 'personal'
JOIN public.virtual_entities AS scope
    ON scope.entity_type = 'project' AND scope.entity_id = COALESCE(p.id, t.recipient_entity_id)
JOIN public.virtual_entities AS n ON n.entity_type = 'ingress' AND n.entity_id = t.ingress_id
WHERE t.status = 'accepted';

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT scope_node, ingress_node, true FROM pg_temp.ingress_lends
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.entity_membership_caps (membership_id, permission, all_fields)
SELECT m.id, b.bit, true
FROM pg_temp.ingress_lends AS l
JOIN public.entity_memberships AS m ON m.virtual_entity_id = l.scope_node AND m.member_entity_id = l.ingress_node AND m.capped
CROSS JOIN (VALUES (1), (2)) AS b(bit)
ON CONFLICT (membership_id, permission) DO UPDATE SET all_fields = true;
