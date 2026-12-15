-- The relations of a resource group with a domain, a project, a user and a storage volume. The
-- rows keep their values; a relation has no id of its own and its primary key is the two ids.
-- A relation row that has no creation time takes the time of this migration.

-- +goose Up

ALTER TABLE public.sgroups_for_domains RENAME TO domain_resource_group_relations;
ALTER TABLE public.domain_resource_group_relations
    DROP CONSTRAINT pk_sgroups_for_domains,
    DROP CONSTRAINT uq_sgroup_domain,
    DROP COLUMN id,
    ADD COLUMN created_at timestamp with time zone DEFAULT now() NOT NULL,
    ADD CONSTRAINT pk_domain_resource_group_relations PRIMARY KEY (domain_id, resource_group_id);
ALTER TABLE public.domain_resource_group_relations RENAME CONSTRAINT fk_sgroups_for_domains_domain_id_domains TO fk_domain_resource_group_relations_domain_id_domains;
ALTER TABLE public.domain_resource_group_relations RENAME CONSTRAINT fk_sgroups_for_domains_resource_group_id_scaling_groups TO fk_domain_resource_group_relations_resource_group_id;
DROP INDEX public.ix_sgroups_for_domains_domain_id;
ALTER INDEX public.ix_sgroups_for_domains_resource_group_id RENAME TO ix_domain_resource_group_relations_resource_group_id;

ALTER TABLE public.sgroups_for_groups RENAME TO project_resource_group_relations;
ALTER TABLE public.project_resource_group_relations RENAME COLUMN "group" TO project_id;
ALTER TABLE public.project_resource_group_relations
    DROP CONSTRAINT pk_sgroups_for_groups,
    DROP CONSTRAINT uq_sgroup_ugroup,
    DROP COLUMN id,
    ADD COLUMN created_at timestamp with time zone DEFAULT now() NOT NULL,
    ADD CONSTRAINT pk_project_resource_group_relations PRIMARY KEY (project_id, resource_group_id);
ALTER TABLE public.project_resource_group_relations RENAME CONSTRAINT fk_sgroups_for_groups_group_groups TO fk_project_resource_group_relations_project_id_projects;
ALTER TABLE public.project_resource_group_relations RENAME CONSTRAINT fk_sgroups_for_groups_resource_group_id_scaling_groups TO fk_project_resource_group_relations_resource_group_id;
DROP INDEX public.ix_sgroups_for_groups_group;
ALTER INDEX public.ix_sgroups_for_groups_resource_group_id RENAME TO ix_project_resource_group_relations_resource_group_id;

-- A relation of a keypair becomes a relation of its user, once for each user and group.
CREATE TABLE public.user_resource_group_relations (
    user_id uuid NOT NULL,
    resource_group_id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_user_resource_group_relations PRIMARY KEY (user_id, resource_group_id),
    CONSTRAINT fk_user_resource_group_relations_user_id_users FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT fk_user_resource_group_relations_resource_group_id FOREIGN KEY (resource_group_id) REFERENCES public.resource_groups(id) ON DELETE CASCADE
);

CREATE INDEX ix_user_resource_group_relations_resource_group_id ON public.user_resource_group_relations USING btree (resource_group_id);

INSERT INTO public.user_resource_group_relations (user_id, resource_group_id)
SELECT k."user", s.resource_group_id
FROM public.sgroups_for_keypairs s
JOIN public.keypairs k ON k.access_key = s.access_key
GROUP BY k."user", s.resource_group_id;

DROP TABLE public.sgroups_for_keypairs;

ALTER TABLE public.resource_group_volume_offers RENAME TO resource_group_storage_volume_relations;
ALTER TABLE public.resource_group_storage_volume_relations RENAME CONSTRAINT pk_resource_group_volume_offers TO pk_resource_group_storage_volume_relations;
ALTER TABLE public.resource_group_storage_volume_relations RENAME CONSTRAINT fk_resource_group_volume_offers_resource_group_id TO fk_resource_group_storage_volume_relations_resource_group_id;
ALTER TABLE public.resource_group_storage_volume_relations RENAME CONSTRAINT fk_resource_group_volume_offers_storage_volume_id TO fk_resource_group_storage_volume_relations_storage_volume_id;
ALTER INDEX public.uq_resource_group_volume_offers_is_default RENAME TO uq_resource_group_storage_volume_relations_is_default;
CREATE INDEX ix_resource_group_storage_volume_relations_storage_volume_id ON public.resource_group_storage_volume_relations USING btree (storage_volume_id);
