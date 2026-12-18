-- name: CreateAuthProvider :one
INSERT INTO auth_providers (
    slug, kind, name, rank, enabled, provisioning, require_approval, role_cap, require_second_factor,
    allowed_acrs, trust_email, email_domains, create_domain_id, create_role, create_resource_policy_id,
    group_claim, settings, secret
)
VALUES (
    @slug, @kind, @name, @rank, @enabled, @provisioning, @require_approval, @role_cap, @require_second_factor,
    @allowed_acrs::text[], @trust_email, @email_domains::text[], sqlc.narg(create_domain_id), sqlc.narg(create_role),
    sqlc.narg(create_resource_policy_id), sqlc.narg(group_claim), @settings::jsonb, sqlc.narg(secret)
)
RETURNING id, slug, kind, name, rank, enabled, provisioning, require_approval, role_cap, require_second_factor,
    allowed_acrs, trust_email, email_domains, create_domain_id, create_role, create_resource_policy_id,
    group_claim, settings, secret, created_at, updated_at;

-- name: GetAuthProvider :one
SELECT id, slug, kind, name, rank, enabled, provisioning, require_approval, role_cap, require_second_factor,
    allowed_acrs, trust_email, email_domains, create_domain_id, create_role, create_resource_policy_id,
    group_claim, settings, secret, created_at, updated_at
FROM auth_providers
WHERE id = @id;

-- name: LockAuthProvider :one
SELECT id, slug, kind, name, rank, enabled, provisioning, require_approval, role_cap, require_second_factor,
    allowed_acrs, trust_email, email_domains, create_domain_id, create_role, create_resource_policy_id,
    group_claim, settings, secret, created_at, updated_at
FROM auth_providers
WHERE id = @id
FOR UPDATE;

-- name: UpdateAuthProvider :one
UPDATE auth_providers
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    rank = COALESCE(sqlc.narg(rank)::integer, rank),
    enabled = COALESCE(sqlc.narg(enabled)::boolean, enabled),
    provisioning = COALESCE(sqlc.narg(provisioning)::varchar, provisioning),
    require_approval = COALESCE(sqlc.narg(require_approval)::boolean, require_approval),
    role_cap = COALESCE(sqlc.narg(role_cap)::varchar, role_cap),
    require_second_factor = COALESCE(sqlc.narg(require_second_factor)::boolean, require_second_factor),
    allowed_acrs = COALESCE(sqlc.narg(allowed_acrs)::text[], allowed_acrs),
    trust_email = COALESCE(sqlc.narg(trust_email)::boolean, trust_email),
    email_domains = COALESCE(sqlc.narg(email_domains)::text[], email_domains),
    create_domain_id = CASE WHEN @set_create_domain_id::boolean THEN sqlc.narg(create_domain_id) ELSE create_domain_id END,
    create_role = CASE WHEN @set_create_role::boolean THEN sqlc.narg(create_role)::varchar ELSE create_role END,
    create_resource_policy_id = CASE WHEN @set_create_resource_policy_id::boolean THEN sqlc.narg(create_resource_policy_id) ELSE create_resource_policy_id END,
    group_claim = CASE WHEN @set_group_claim::boolean THEN sqlc.narg(group_claim)::varchar ELSE group_claim END,
    settings = COALESCE(sqlc.narg(settings)::jsonb, settings),
    secret = CASE WHEN @set_secret::boolean THEN sqlc.narg(secret)::text ELSE secret END,
    updated_at = now()
WHERE id = @id
RETURNING id, slug, kind, name, rank, enabled, provisioning, require_approval, role_cap, require_second_factor,
    allowed_acrs, trust_email, email_domains, create_domain_id, create_role, create_resource_policy_id,
    group_claim, settings, secret, created_at, updated_at;

-- name: ListAuthProviderSecrets :many
SELECT id, secret
FROM auth_providers
WHERE id = ANY(@ids::uuid[]);

-- name: ListAuthProviderGroupProjects :many
SELECT auth_provider_id, group_value, project_id
FROM auth_provider_project_relations
WHERE auth_provider_id = ANY(@ids::uuid[])
ORDER BY auth_provider_id, group_value, project_id;

-- name: DeleteAuthProviderGroupProjects :exec
DELETE FROM auth_provider_project_relations
WHERE auth_provider_id = @auth_provider_id;

-- name: InsertAuthProviderGroupProjects :exec
INSERT INTO auth_provider_project_relations (auth_provider_id, group_value, project_id)
SELECT @auth_provider_id::uuid, g.group_value, g.project_id
FROM (
    SELECT unnest(@group_values::text[]) AS group_value, unnest(@project_ids::uuid[]) AS project_id
) AS g;

-- name: AuthProviderHasSlug :one
SELECT EXISTS (SELECT 1 FROM auth_providers WHERE id = @id AND slug = @slug)::boolean;

-- name: AuthProviderHasIdentities :one
SELECT EXISTS (SELECT 1 FROM user_identities WHERE auth_provider_id = @id)::boolean;

-- name: PurgeAuthProvider :execrows
DELETE FROM auth_providers
WHERE id = @id;
