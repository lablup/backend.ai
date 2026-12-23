# store/api/secretreencrypt: Guardrails

BEP-1065. The status and the re-encryption of the stored secrets. The domain types and the two operations are in `internal/domain/secretreencrypt`.

| Part | Rule |
|---|---|
| Columns | `targets.go` lists the secret columns the pass covers: `credentials.secret`, `notification_channels.secret`, `ssh_keypairs.private_key`, `auth_providers.secret`, `user_identities.refresh_token`, `login_challenges.carry`, `login_sessions.id_token`, `users.totp_key`, `data_sources.secret`, `deployment_group_dependencies.token`. The associated data of `refresh_token`, `carry`, `id_token` and `token` also has the row id (`secretcol.NewRowBound`), so the pass decrypts and encrypts them with the id of the row. A column joins by being listed there and in `queries.sql` (a `List` and a `Replace` query); the associated data of its values is `<table>.<column>` (`secretcol`). The entity that owns a column reads and writes it with the same `secretcol.Column` |
| `Status` | A `pipeline.Read` with the global READ (`secretreencrypt.StatusOperation`): a superadmin and a monitor pass it, any other role is `Forbidden`. It reads the primary and counts every non-NULL value per column, provider and key id; a plaintext value is `plain` with no key id |
| `Reencrypt` | One `pipeline.Write` for each chunk of `chunkSize` rows, with `rbac.SuperadminRequirement` (`secretreencrypt.ReencryptOperation`): a monitor is `Forbidden` and the first chunk writes nothing. Each chunk is its own transaction and its own audit entry, named by the column (`pipeline.AuditDetailer`). A failure stops the pass; the chunks before it are valid and a new pass continues. The status after the pass is part of the result |
| Rows | A pass takes the rows after an id in id order. It decrypts the stored value and encrypts the plaintext through the write provider: a new data encryption key for every row, no row skipped. The write is `UPDATE ... WHERE id = $id AND <column> = <value read>`, so a value that changed after the read stays; it is not counted. A value equal to the new one (plaintext to plaintext) is not written |
| Errors | A value that does not decrypt or parse is `Internal`; the message names the column and the row id, never the value. A NULL value is not a secret and is skipped |
| `Runner` | The same pass with no acting user and no gate, on the pool, for `manager secrets` (`internal/manager/app/secretscmd.go`). It records no audit entry |

- The chunk size is a constant, not an argument of the API.
- `users.totp_key` is `text` since `0069_login_foundation.sql`; a key stored as plain text stays readable and the pass encrypts it.
- `keypairs.secret_key` is not listed: v2 does not use the table (RP-875 removes it).
- `keypairs.ssh_private_key` is not listed: v2 does not use the table; `ssh_keypairs.private_key` is the column.
