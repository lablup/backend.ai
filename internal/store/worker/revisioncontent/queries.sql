-- name: ListIncompleteRevisions :many
-- The revisions of the deployments that are not ending whose content is not complete, after
-- @after in the order of their ids. A model revision is listed once it has its ports: the fill of
-- the ports also writes its command and its environment.
SELECT v.id
FROM deployment_revisions v
JOIN deployments d ON d.id = v.deployment_id
WHERE v.id > @after::uuid
    AND NOT v.content_complete
    AND d.state <> 'terminated' AND d.desired_state <> 'terminated'
    AND NOT EXISTS (SELECT 1 FROM model_revisions m WHERE m.deployment_revision_id = v.id AND m.runtime_variant_id IS NOT NULL
        AND NOT EXISTS (SELECT 1 FROM deployment_revision_ports p WHERE p.deployment_revision_id = v.id))
ORDER BY v.id
LIMIT @lim;
