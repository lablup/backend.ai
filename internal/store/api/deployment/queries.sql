-- name: GetDeployment :one
SELECT id, name, domain_id, project_id, resource_group_id, creator_id, owner_id, tags, desired_state, state, target_revision_id, primary_replica_group_id, target_replica_group_id, replica_count, desired_replica_count, open_to_public, url, strategy, strategy_settings, revision_history_limit, deploying_timeout_seconds, agent_selection_policy, created_at, updated_at, terminated_at
FROM deployments
WHERE id = @id;

-- name: LockDeployment :one
SELECT id, name, domain_id, project_id, resource_group_id, creator_id, owner_id, tags, desired_state, state, target_revision_id, primary_replica_group_id, target_replica_group_id, replica_count, desired_replica_count, open_to_public, url, strategy, strategy_settings, revision_history_limit, deploying_timeout_seconds, agent_selection_policy, created_at, updated_at, terminated_at
FROM deployments
WHERE id = @id
FOR UPDATE;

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
WHERE id = @id AND desired_state <> 'terminated'
RETURNING id, name, domain_id, project_id, resource_group_id, creator_id, owner_id, tags, desired_state, state, target_revision_id, primary_replica_group_id, target_replica_group_id, replica_count, desired_replica_count, open_to_public, url, strategy, strategy_settings, revision_history_limit, deploying_timeout_seconds, agent_selection_policy, created_at, updated_at, terminated_at;
