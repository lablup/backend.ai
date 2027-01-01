---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-12-30
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 Chat Connections

## Goals

Save the connection of an OpenAI-compatible endpoint a user chats with on the v2 server, for the same user on any browser.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| Saved connections | Partly. Create, read and search exist (`api/graphql/chat-connection.graphqls`). No update or delete | Another browser reads, updates and deletes a saved connection | BAI-3851, BAI-3852 |
| Encrypted API key | Done. A re-encryption target (`internal/store/api/secretreencrypt/targets.go`) | With encryption on, the DB holds ciphertext only, and re-encryption moves it to the new key | BAI-3851 |
| Plaintext read by the owner | Done. `revealChatConnectionApiKey` and a REST `POST` (`internal/store/api/chatconnection/reveal.go`) | Only a login session of the owner gets the plaintext, and an audit log is left | BAI-3853 |
| Use by chat page and assistant | Not yet. The assistant saves only the address in `userConfig` (WebUI `webUIAssistantPrompt.ts`) | After a reload the user chats without typing the API key again | (WebUI Epic) |

## Non-goals

- Forwarding chat requests through the WebUI server or the Manager, and saving conversations: not covered.
- Sharing a connection, and read and management by an admin: not covered.
- Issue and verification of the personal access token of a deployment: BEP-1092 covers them.
- CORS settings and connection check of an endpoint: the browser does them directly, as now.
- Plaintext read of the API key from the SDK and the CLI: not covered.
- Stored form of a secret, key management and the setting that turns encryption on: BEP-1065 applies.

## Design

### Saved connections and their owner

![Owner of a connection and the permission decision](BEP-1109/ownership.svg)

A connection is a field of the user, like an SSH key or a personal token, and one field of the user is added to the Organization group of the architecture guide. It has no node in the permission graph, so READ or UPDATE of the user is decided, and then the store checks again in every operation that the requester is the owner. A superadmin and a monitor are rejected on the connection of another user too, and so is a request that acts as another user.

| `chat_connections` column (API) | Rule |
|---|---|
| `user_id` (`userId`) | Owner. Not changed after create. Deleted with the user on a user purge (FK `ON DELETE CASCADE`) |
| `name` | Required, 1 to 64 characters, unique within the user. A duplicate is 409 |
| `base_url` (`baseUrl`) | Required `http` or `https` address, up to 2048 characters. A trailing `/` is removed. User info, a query, a fragment, a space, an empty port or a port outside 1 to 65535 is 400 |
| `api_key` (`apiKey`, `hasApiKey`) | Optional, up to 8192 bytes. Reads and searches answer `hasApiKey` only; the plaintext comes from the plaintext read only |
| `model` | Optional, up to 256 characters. When empty, the page picks from the model list of the endpoint |

| Operation (GraphQL) | Rule |
|---|---|
| `createMyChatConnection` | Creates a connection of the requester. No input names another user |
| `chatConnection(id)`, `myChatConnections` | Get and search by the owner |
| `updateChatConnection` | An omitted `apiKey` keeps the key, `null` removes it, an empty string is 400 |
| Address change by `updateChatConnection` | 400 when the scheme, host or port changes, a key is saved and `apiKey` is omitted |
| `purgeChatConnection` | The owner deletes at once. No state transition, no soft delete. REST is `/v2/chat-connections` |

Rejected: an entity of its own. A value without sharing and admin management would get the permission graph, roles and sharing.

### API key encryption and plaintext read

![Saving the API key and reading its plaintext](BEP-1109/reveal.svg)

`chat_connections.api_key` is a secret column that adds the row id to the associated data, so ciphertext copied to another row is not decrypted. The plaintext read is a write operation, so that an audit log is left (GraphQL mutation `revealChatConnectionApiKey`, REST `POST`).

| Storage | Rule |
|---|---|
| Form | Stored form of BEP-1065. When the write provider is `plain` (the default), plaintext, like other secrets |
| Re-encryption | Added to the target columns of `secretreencrypt`, and counted in the status read |
| Logs, errors | The plaintext type is masked when printed. Errors and audit logs hold neither the key nor the ciphertext |

| Plaintext read | Rule |
|---|---|
| Requester | The owner only. Every other user is rejected, a superadmin and a monitor included |
| Act-as | Rejected whatever the permission of the target user (`OwnActor`, audit log of the denial) |
| Authentication method | Login session only. A personal token and a CLI token are 403. The method is added to the request context |
| Response | `apiKey` alone. `null` when no key is saved |
| Record | An audit log per success, denial and failure: requester, target user, operation name, connection id |

Rejected: the plaintext as a field of the query API. A read leaves no audit log, and a list read returns every key.

### Use by the chat page and the assistant

![Where the WebUI saves](BEP-1109/webui.svg)

The WebUI reads the plaintext when a connection is chosen, keeps it in memory only as now, and calls the endpoint from the browser. The choice of the assistant is not merged into the app config, and `webuiAssistant` of `userConfig` refers to a connection id. The access token of a deployment is not saved: a one-day personal token of BEP-1092 stays in browser memory, one per ingress is reused, a new one is issued from 5 minutes before the expiry or after a 401 of the app, and the previous one is purged on replacement and on logout.

| Chat target | Saved value | API key |
|---|---|---|
| Endpoint typed on the chat page | `chat_connections`. The conversation record in the browser holds the connection id | Plaintext read |
| Endpoint typed for the assistant | `userConfig.webuiAssistant.connectionId` (`hasApiKey` is removed) | Plaintext read |
| Deployment (chat page, assistant) | Deployment id and address, as now. No connection is made | Personal access token issue |
| The referred connection is deleted | A get of the id finds nothing | Choose a connection again |

Rejected: the key in `userConfig` of the app config. No encryption or re-encryption, and no record of a plaintext read.

## Impact

- Permission: an admin cannot read or delete the connection of another user. A user purge deletes it.
- Security: without encryption turned on, the key of an external service stays as plaintext in the DB.
- Security: the plaintext read is in browser memory, where a script of the same origin can read it.
- Compatibility: the user saves a typed address of the assistant once more to make it a connection.
- Deployment chat: a token not purged (failed purge, reload, tab close) stays listed and is valid until it expires.

## Implementation Order

1. Create, read, update and delete of connections (BAI-3851, BAI-3852): the key is saved as ciphertext and re-encrypted
2. Plaintext read (after 1, BAI-3853): only a login session of the owner, with an audit log
3. WebUI chat page (after 2, WebUI Epic): chat on another browser with a saved connection
4. WebUI assistant (after 3, WebUI Epic): no key typed again after a reload

## References

- [BEP-1065](BEP-1065-encrypted-secret-key-storage.md): stored form of a secret and re-encryption
- [BEP-1092](BEP-1092-v2-app-access.md): access token of an ingress
- [BEP-1093](BEP-1093-v2-credentials.md): login session, token, act-as
- [v2 architecture guide](../docs/architecture/KNOWLEDGE.md)
