-- name: CreateBootstrapScript :one
INSERT INTO bootstrap_scripts (user_id)
VALUES (@user_id)
RETURNING id, user_id, created_at;

-- name: CreateBootstrapScriptRevision :one
INSERT INTO bootstrap_script_revisions (script_id, revision_number, script, creator_id)
VALUES (
    @script_id,
    (SELECT COALESCE(MAX(r.revision_number), 0) + 1 FROM bootstrap_script_revisions r WHERE r.script_id = @script_id),
    @script, @creator_id
)
RETURNING id, script_id, revision_number, script, creator_id, created_at;

-- name: GetBootstrapScript :one
SELECT s.id, s.user_id, s.created_at,
    EXISTS (SELECT 1 FROM user_default_bootstrap_scripts d WHERE d.script_id = s.id) AS is_default,
    COALESCE((SELECT r.id FROM bootstrap_script_revisions r WHERE r.script_id = s.id ORDER BY r.revision_number DESC LIMIT 1),
        '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS latest_revision_id
FROM bootstrap_scripts s
WHERE s.id = @id;

-- name: LockBootstrapScript :one
SELECT s.id, s.user_id, s.created_at,
    EXISTS (SELECT 1 FROM user_default_bootstrap_scripts d WHERE d.script_id = s.id) AS is_default,
    COALESCE((SELECT r.id FROM bootstrap_script_revisions r WHERE r.script_id = s.id ORDER BY r.revision_number DESC LIMIT 1),
        '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS latest_revision_id
FROM bootstrap_scripts s
WHERE s.id = @id
FOR UPDATE OF s;

-- name: ListBootstrapScriptOwners :many
SELECT id, user_id FROM bootstrap_scripts WHERE id = ANY(@ids::uuid[]);

-- name: UpsertDefaultBootstrapScript :exec
INSERT INTO user_default_bootstrap_scripts (user_id, script_id)
VALUES (@user_id, @script_id)
ON CONFLICT (user_id) DO UPDATE SET script_id = EXCLUDED.script_id;

-- name: DeleteDefaultBootstrapScript :execrows
DELETE FROM user_default_bootstrap_scripts WHERE script_id = @script_id;

-- name: DeleteBootstrapScript :execrows
DELETE FROM bootstrap_scripts WHERE id = @id;

-- name: BootstrapScriptIsDefault :one
SELECT EXISTS (SELECT 1 FROM user_default_bootstrap_scripts WHERE script_id = @id) AS is_default;

-- name: LatestBootstrapScriptRevisions :many
SELECT DISTINCT ON (r.script_id) r.script_id, r.id
FROM bootstrap_script_revisions r
WHERE r.script_id = ANY(@script_ids::uuid[])
ORDER BY r.script_id, r.revision_number DESC;

-- name: DefaultBootstrapScripts :many
SELECT script_id FROM user_default_bootstrap_scripts WHERE script_id = ANY(@script_ids::uuid[]);

-- name: ListBootstrapScriptRevisionOwners :many
SELECT r.id, s.user_id
FROM bootstrap_script_revisions r
JOIN bootstrap_scripts s ON s.id = r.script_id
WHERE r.id = ANY(@ids::uuid[]);

-- name: GetBootstrapScriptRevision :one
SELECT id, script_id, revision_number, script, creator_id, created_at
FROM bootstrap_script_revisions
WHERE id = @id;
