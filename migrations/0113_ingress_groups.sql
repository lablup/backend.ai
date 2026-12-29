-- BEP-1092: the ingress groups, the ingresses of the clusters and the domains and projects that
-- may use a group. A group of each purpose is the default, and one default public and one default
-- authenticated group are made with no domain name, which the administrator sets later. The
-- domains and projects that exist may use both: each gets the relation row and, as a relation made
-- through the API, the scope governing the group under READ and the rows that share the group to
-- the domain or project with READ.

-- +goose Up

-- https_ports and tcp_ports are the port pool of the group. An empty allowed_client_ips allows
-- every address.
CREATE TABLE public.ingress_groups (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    name character varying(64) NOT NULL,
    purpose character varying(16) NOT NULL,
    network character varying(16) NOT NULL,
    wildcard_domain character varying(189),
    https_ports integer[] DEFAULT '{}' NOT NULL,
    tcp_ports integer[] DEFAULT '{}' NOT NULL,
    allowed_client_ips cidr[] DEFAULT '{}' NOT NULL,
    is_default boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_ingress_groups PRIMARY KEY (id),
    CONSTRAINT uq_ingress_groups_name UNIQUE (name),
    CONSTRAINT uq_ingress_groups_wildcard_domain UNIQUE (wildcard_domain),
    CONSTRAINT ck_ingress_groups_name CHECK (char_length(name) BETWEEN 1 AND 64),
    CONSTRAINT ck_ingress_groups_purpose CHECK (purpose IN ('public', 'authenticated')),
    CONSTRAINT ck_ingress_groups_network CHECK (network IN ('external', 'internal')),
    CONSTRAINT ck_ingress_groups_wildcard_domain CHECK (wildcard_domain <> '' AND wildcard_domain = lower(wildcard_domain)),
    CONSTRAINT ck_ingress_groups_https_ports CHECK (array_position(https_ports, NULL) IS NULL AND 1 <= ALL (https_ports) AND 65535 >= ALL (https_ports)),
    -- 443 is the default port of an HTTP app, so no TCP listener takes it.
    CONSTRAINT ck_ingress_groups_tcp_ports CHECK (array_position(tcp_ports, NULL) IS NULL AND 1 <= ALL (tcp_ports) AND 65535 >= ALL (tcp_ports) AND 443 <> ALL (tcp_ports)),
    CONSTRAINT ck_ingress_groups_ports_disjoint CHECK (NOT (https_ports && tcp_ports))
);

-- At most one default group for each purpose.
CREATE UNIQUE INDEX uq_ingress_groups_default_purpose ON public.ingress_groups USING btree (purpose) WHERE is_default;

-- ingresses: the place a cluster takes the app requests of a group. `kind` selects the
-- implementation and `settings` holds the values only that implementation reads. gateway_namespace
-- and gateway_name name the Gateway of a `kubernetes` ingress.
CREATE TABLE public.ingresses (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    ingress_group_id uuid NOT NULL,
    execution_environment_id uuid NOT NULL,
    kind character varying(64) NOT NULL,
    settings jsonb DEFAULT '{}' NOT NULL,
    gateway_namespace character varying(63),
    gateway_name character varying(253),
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_ingresses PRIMARY KEY (id),
    CONSTRAINT uq_ingresses_ingress_group_id_execution_environment_id UNIQUE (ingress_group_id, execution_environment_id),
    -- A Gateway of a cluster serves one ingress.
    CONSTRAINT uq_ingresses_gateway UNIQUE (execution_environment_id, gateway_namespace, gateway_name),
    CONSTRAINT fk_ingresses_ingress_group_id_ingress_groups FOREIGN KEY (ingress_group_id) REFERENCES public.ingress_groups(id),
    CONSTRAINT fk_ingresses_execution_environment_id_execution_environments FOREIGN KEY (execution_environment_id) REFERENCES public.execution_environments(id),
    CONSTRAINT ck_ingresses_kind CHECK (kind ~ '^[a-z][a-z0-9_-]*$'),
    CONSTRAINT ck_ingresses_settings_object CHECK (jsonb_typeof(settings) = 'object'),
    CONSTRAINT ck_ingresses_settings_size CHECK (octet_length(settings::text) <= 8192),
    CONSTRAINT ck_ingresses_gateway_namespace CHECK (gateway_namespace <> ''),
    CONSTRAINT ck_ingresses_gateway_name CHECK (gateway_name <> ''),
    CONSTRAINT ck_ingresses_kubernetes_gateway CHECK (kind <> 'kubernetes' OR (gateway_namespace IS NOT NULL AND gateway_name IS NOT NULL))
);

CREATE INDEX ix_ingresses_settings ON public.ingresses USING gin (settings jsonb_path_ops);

-- A domain or a project may use an ingress group.
CREATE TABLE public.entity_ingress_group_relations (
    ingress_group_id uuid NOT NULL,
    entity_type character varying(32) NOT NULL,
    entity_id uuid NOT NULL,
    CONSTRAINT pk_entity_ingress_group_relations PRIMARY KEY (ingress_group_id, entity_type, entity_id),
    CONSTRAINT fk_entity_ingress_group_relations_ingress_group_id FOREIGN KEY (ingress_group_id) REFERENCES public.ingress_groups(id) ON DELETE CASCADE,
    CONSTRAINT fk_entity_ingress_group_relations_virtual_entities FOREIGN KEY (entity_type, entity_id) REFERENCES public.virtual_entities(entity_type, entity_id) ON DELETE CASCADE,
    CONSTRAINT ck_entity_ingress_group_relations_entity_type CHECK (entity_type IN ('domain', 'project'))
);

CREATE INDEX ix_entity_ingress_group_relations_entity ON public.entity_ingress_group_relations USING btree (entity_type, entity_id);

INSERT INTO public.ingress_groups (name, purpose, network, is_default)
VALUES ('default-public', 'public', 'external', true), ('default-authenticated', 'authenticated', 'external', true);

-- The nodes of the groups, and of a domain or a project that has none.
INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'ingress_group', id FROM public.ingress_groups
UNION ALL SELECT 'domain', id FROM public.domains
UNION ALL SELECT 'project', id FROM public.projects
ON CONFLICT (entity_type, entity_id) DO NOTHING;

-- The self rows, and the own and govern rows of the scopes each node is created in, as the API
-- makes them: the global scope for a group and a domain, the domain and the global scope for a
-- project. A node that has the rows keeps them.
CREATE TEMPORARY TABLE pg_temp.ingress_holder_nodes ON COMMIT DROP AS
SELECT v.id AS node, v.id AS holder_node
FROM public.virtual_entities v
WHERE v.entity_type IN ('ingress_group', 'domain', 'project')
UNION ALL
SELECT v.id, g.id
FROM public.virtual_entities v
CROSS JOIN (
    SELECT gv.id
    FROM public.virtual_entities gv
    JOIN public.global_entities ge ON ge.id = gv.entity_id
    WHERE gv.entity_type = 'global' AND ge.name = 'global') g
WHERE v.entity_type IN ('ingress_group', 'domain', 'project')
UNION ALL
SELECT pv.id, dv.id
FROM public.projects p
JOIN public.virtual_entities pv ON pv.entity_type = 'project' AND pv.entity_id = p.id
JOIN public.virtual_entities dv ON dv.entity_type = 'domain' AND dv.entity_id = p.domain_id;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT holder_node, node, false FROM pg_temp.ingress_holder_nodes
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT node, holder_node, NULL FROM pg_temp.ingress_holder_nodes
ON CONFLICT DO NOTHING;

INSERT INTO public.entity_ingress_group_relations (ingress_group_id, entity_type, entity_id)
SELECT g.id, e.entity_type, e.entity_id
FROM public.ingress_groups g
CROSS JOIN (
    SELECT 'domain'::character varying AS entity_type, id AS entity_id FROM public.domains
    UNION ALL
    SELECT 'project', id FROM public.projects) e;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT gn.id, sn.id, 1
FROM public.entity_ingress_group_relations r
JOIN public.virtual_entities gn ON gn.entity_type = 'ingress_group' AND gn.entity_id = r.ingress_group_id
JOIN public.virtual_entities sn ON sn.entity_type = r.entity_type AND sn.entity_id = r.entity_id
ON CONFLICT DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT gn.id, sn.id, true
FROM public.entity_ingress_group_relations r
JOIN public.virtual_entities gn ON gn.entity_type = 'ingress_group' AND gn.entity_id = r.ingress_group_id
JOIN public.virtual_entities sn ON sn.entity_type = r.entity_type AND sn.entity_id = r.entity_id
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.entity_membership_caps (membership_id, permission, all_fields)
SELECT m.id, 1, true
FROM public.entity_ingress_group_relations r
JOIN public.virtual_entities gn ON gn.entity_type = 'ingress_group' AND gn.entity_id = r.ingress_group_id
JOIN public.virtual_entities sn ON sn.entity_type = r.entity_type AND sn.entity_id = r.entity_id
JOIN public.entity_memberships m ON m.virtual_entity_id = gn.id AND m.member_entity_id = sn.id AND m.capped
ON CONFLICT (membership_id, permission) DO NOTHING;

-- The READ of an ingress group for the seed presets that read a resource group of their domain or
-- project. A preset and a role that gain a row get a new `updated_at`.
WITH added AS (
    INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission)
    SELECT rp.id, 'ingress_group', 1
    FROM public.role_presets AS rp
    WHERE rp.scope_id IS NULL
      AND (rp.name, rp.scope_type) IN (('domain_admin', 'domain'), ('domain_member', 'domain'), ('project_admin', 'project'), ('project_member', 'project'))
    ON CONFLICT (role_preset_id, entity_type, permission) DO NOTHING
    RETURNING role_preset_id
)
UPDATE public.role_presets SET updated_at = now() WHERE id IN (SELECT role_preset_id FROM added);

WITH added AS (
    INSERT INTO public.permissions (role_id, entity_type, permission, all_fields)
    SELECT r.id, 'ingress_group', 1, true
    FROM public.roles AS r
    JOIN public.role_presets AS rp ON rp.id = r.role_preset_id
    WHERE rp.scope_id IS NULL
      AND (rp.name, rp.scope_type) IN (('domain_admin', 'domain'), ('domain_member', 'domain'), ('project_admin', 'project'), ('project_member', 'project'))
    ON CONFLICT (role_id, entity_type, permission) DO NOTHING
    RETURNING role_id
)
UPDATE public.roles SET updated_at = now() WHERE id IN (SELECT role_id FROM added);
