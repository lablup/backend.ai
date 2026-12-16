-- name: ListCredentialSecrets :many
SELECT id::uuid AS id, secret::text AS stored
FROM credentials
WHERE id > @after::uuid
ORDER BY id
LIMIT @page_size;

-- name: ReplaceCredentialSecret :execrows
UPDATE credentials
SET secret = @new_value
WHERE id = @id::uuid AND secret = @old_value;

-- name: ListNotificationChannelSecrets :many
SELECT id::uuid AS id, secret::text AS stored
FROM notification_channels
WHERE id > @after::uuid AND secret IS NOT NULL
ORDER BY id
LIMIT @page_size;

-- name: ReplaceNotificationChannelSecret :execrows
UPDATE notification_channels
SET secret = @new_value
WHERE id = @id::uuid AND secret = @old_value;

-- name: ListSSHKeypairPrivateKeys :many
SELECT id::uuid AS id, private_key::text AS stored
FROM ssh_keypairs
WHERE id > @after::uuid AND private_key IS NOT NULL
ORDER BY id
LIMIT @page_size;

-- name: ReplaceSSHKeypairPrivateKey :execrows
UPDATE ssh_keypairs
SET private_key = @new_value
WHERE id = @id::uuid AND private_key = @old_value;
