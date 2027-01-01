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

-- name: ListAuthProviderSecrets :many
SELECT id::uuid AS id, secret::text AS stored
FROM auth_providers
WHERE id > @after::uuid AND secret IS NOT NULL
ORDER BY id
LIMIT @page_size;

-- name: ReplaceAuthProviderSecret :execrows
UPDATE auth_providers
SET secret = @new_value
WHERE id = @id::uuid AND secret = @old_value;

-- name: ListUserIdentityRefreshTokens :many
SELECT id::uuid AS id, refresh_token::text AS stored
FROM user_identities
WHERE id > @after::uuid AND refresh_token IS NOT NULL
ORDER BY id
LIMIT @page_size;

-- name: ReplaceUserIdentityRefreshToken :execrows
UPDATE user_identities
SET refresh_token = @new_value
WHERE id = @id::uuid AND refresh_token = @old_value;

-- name: ListLoginChallengeCarries :many
SELECT id::uuid AS id, carry::text AS stored
FROM login_challenges
WHERE id > @after::uuid AND carry IS NOT NULL
ORDER BY id
LIMIT @page_size;

-- name: ReplaceLoginChallengeCarry :execrows
UPDATE login_challenges
SET carry = @new_value
WHERE id = @id::uuid AND carry = @old_value;

-- name: ListUserTotpKeys :many
SELECT id::uuid AS id, totp_key::text AS stored
FROM users
WHERE id > @after::uuid AND totp_key IS NOT NULL
ORDER BY id
LIMIT @page_size;

-- name: ReplaceUserTotpKey :execrows
UPDATE users
SET totp_key = @new_value
WHERE id = @id::uuid AND totp_key = @old_value;

-- name: ListLoginSessionIDTokens :many
SELECT id::uuid AS id, id_token::text AS stored
FROM login_sessions
WHERE id > @after::uuid AND id_token IS NOT NULL
ORDER BY id
LIMIT @page_size;

-- name: ReplaceLoginSessionIDToken :execrows
UPDATE login_sessions
SET id_token = @new_value
WHERE id = @id::uuid AND id_token = @old_value;

-- name: ListDataSourceSecrets :many
SELECT id::uuid AS id, secret::text AS stored
FROM data_sources
WHERE id > @after::uuid AND secret IS NOT NULL
ORDER BY id
LIMIT @page_size;

-- name: ReplaceDataSourceSecret :execrows
UPDATE data_sources
SET secret = @new_value
WHERE id = @id::uuid AND secret = @old_value;

-- name: ListDeploymentGroupDependencyTokens :many
SELECT id::uuid AS id, token::text AS stored
FROM deployment_group_dependencies
WHERE id > @after::uuid AND token IS NOT NULL
ORDER BY id
LIMIT @page_size;

-- name: ReplaceDeploymentGroupDependencyToken :execrows
UPDATE deployment_group_dependencies
SET token = @new_value
WHERE id = @id::uuid AND token = @old_value;

-- name: ListChatConnectionAPIKeys :many
SELECT id::uuid AS id, api_key::text AS stored
FROM chat_connections
WHERE id > @after::uuid AND api_key IS NOT NULL
ORDER BY id
LIMIT @page_size;

-- name: ReplaceChatConnectionAPIKey :execrows
UPDATE chat_connections
SET api_key = @new_value
WHERE id = @id::uuid AND api_key = @old_value;
