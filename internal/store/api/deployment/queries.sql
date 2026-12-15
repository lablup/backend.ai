-- name: GetDeployment :one
SELECT d.id,
       d.name,
       d.domain_id,
       d.project_id,
       d.resource_group_id,
       d.creator_id,
       d.owner_id,
       d.tags,
       d.desired_state,
       d.state,
       d.target_revision_id,
       d.primary_replica_group_id,
       d.target_replica_group_id,
       d.replica_count,
       d.desired_replica_count,
       d.open_to_public,
       d.url,
       d.strategy,
       d.strategy_settings,
       d.revision_history_limit,
       d.deploying_timeout_seconds,
       d.agent_selection_policy,
       d.created_at,
       d.updated_at,
       d.terminated_at,
       rg.current_revision_id
FROM deployments d
LEFT JOIN replica_groups rg ON rg.id = d.primary_replica_group_id
WHERE d.id = @id;

-- name: LockDeployment :one
SELECT d.id,
       d.name,
       d.domain_id,
       d.project_id,
       d.resource_group_id,
       d.creator_id,
       d.owner_id,
       d.tags,
       d.desired_state,
       d.state,
       d.target_revision_id,
       d.primary_replica_group_id,
       d.target_replica_group_id,
       d.replica_count,
       d.desired_replica_count,
       d.open_to_public,
       d.url,
       d.strategy,
       d.strategy_settings,
       d.revision_history_limit,
       d.deploying_timeout_seconds,
       d.agent_selection_policy,
       d.created_at,
       d.updated_at,
       d.terminated_at,
       rg.current_revision_id
FROM deployments d
LEFT JOIN replica_groups rg ON rg.id = d.primary_replica_group_id
WHERE d.id = @id
FOR UPDATE OF d;

-- name: ListCurrentRevisions :many
SELECT d.id, rg.current_revision_id
FROM deployments d
JOIN replica_groups rg ON rg.id = d.primary_replica_group_id
WHERE d.id = ANY(@ids::uuid[]) AND rg.current_revision_id IS NOT NULL;

-- name: UpdateDeployment :one
UPDATE deployments
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    tags = COALESCE(sqlc.narg(tags)::varchar[], tags),
    open_to_public = COALESCE(sqlc.narg(open_to_public)::boolean, open_to_public),
    replica_count = COALESCE(sqlc.narg(replica_count)::int, replica_count),
    desired_replica_count = CASE
        WHEN sqlc.narg(replica_count)::int IS NOT NULL THEN NULL
        ELSE desired_replica_count
    END,
    strategy = COALESCE(sqlc.narg(strategy)::varchar, strategy),
    strategy_settings = COALESCE(sqlc.narg(strategy_settings)::jsonb, strategy_settings),
    revision_history_limit = COALESCE(sqlc.narg(revision_history_limit)::int, revision_history_limit),
    deploying_timeout_seconds = COALESCE(sqlc.narg(deploying_timeout_seconds)::int, deploying_timeout_seconds),
    agent_selection_policy = COALESCE(sqlc.narg(agent_selection_policy)::varchar, agent_selection_policy),
    updated_at = now()
WHERE deployments.id = @id AND deployments.desired_state <> 'terminated'
RETURNING deployments.id;

-- name: TerminateDeployment :one
UPDATE deployments
SET desired_state = 'terminated',
    force_requested_at = CASE WHEN @force::boolean THEN now() ELSE force_requested_at END,
    updated_at = now()
WHERE id = @id AND desired_state <> 'terminated'
RETURNING id;
