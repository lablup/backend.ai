---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-12-09
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 Entity Extensions

## Goals

The implementation each entity row selects (entity extension) is registered through an interface whether it is built in or a plugin, and the DB schema, writes, reads and the API follow the same rules for every entity extension.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| Entity extension registration | No path registers an entity extension (`internal/`) | Built-in and plugin entity extensions enter the same registry and a row references one by name | (issue pending) |
| Entity extension value validation | The values of each entity extension are unvalidated json (`migrations/0001_initial_schema.sql`) | An invalid value gets 400 with the field path, and an unknown field is rejected | (issue pending) |
| Typed jsonb | A jsonb column is `[]byte` (`internal/store/postgres/AGENTS.md`) | The store reads and writes jsonb as a Go struct | (issue pending) |
| Entity extension list | No API tells the entity extensions and the shape of their values (`api/graphql`) | A client gets the JSON Schema of the values of each entity extension from the entity API | (issue pending) |
| Enabling and disabling entity extensions | No setting disables an entity extension (`internal/`) | An entity extension an operator disabled is left out of the list, new rows and the behavior of existing rows | (issue pending) |
| Entity extension value filter | No jsonb condition (`internal/store/postgres/search/cond.go`) | An equality condition on a declared key uses an index | (issue pending) |
| Secret separation | Secrets are plaintext columns (`migrations/0001_initial_schema.sql`) | The values of a secret-taking entity extension are stored only in the BEP-1065 format | (issue pending) |

## Non-goals

- Loading, versions, checksums and the `settings` JSON Schema of plugins: BEP-1088 covers them.
- The encryption format, key providers and re-encryption: BEP-1065 covers them.
- Observed values and results returned by a plugin (network `options`): BEP-1087 applies.
- Behavior per entity kind (registry rescan, deployment steps, authentication flow): each entity Epic settles it.
- When the storage proxy volume settings move to the DB: the v2 Storage Proxy BEP covers it.
- A single secret unrelated to an entity extension (`users.totp_key` and others): BEP-1065 applies.
- Node-bound implementations (accelerator, network driver): the config file (`config`) of BEP-1088 applies.

## Design

### Registering, enabling and disabling entity extensions

![Entity extension interface and registry](BEP-1096/interface.svg)

Each entity kind has one entity extension interface and one registry in code: `app` registers a built-in entity extension through its constructor, and a plugin entity extension is loaded as BEP-1088 describes and enters the same registry. The registry, value validation and the conversion of a Go struct to a JSON Schema are common parts independent of the entity kind, and the interface and the entity extension declarations of each kind live in the domain package of that entity. The DB and the API decide the entity extension name an entity row uses, its values (`settings`) and whether an operator disabled it, and `config` holds only values that must not change at runtime, such as the executable path and the checksum.

| The interface provides | Meaning |
|---|---|
| Name | The value of the row's entity extension name column. Built-in and plugin entity extensions share one name space |
| `settings` shape | A Go struct for a built-in, a JSON Schema for a plugin |
| `secret` shape | Optional. Only an entity extension that takes secrets provides it |
| Validation | Value rules after the shape check. An error carries the field path |
| Query keys | `settings` keys that accept an equality condition. string, integer or boolean, at most 8 |
| Can be disabled | Yes by default. Only an entity extension that cannot be disabled is marked (superadmin local password) |
| Behavior | The methods the entity kind defines |

![Enabling and disabling entity extensions](BEP-1096/enable.svg)

| Enabling and disabling | Rule |
|---|---|
| Storage | `entity_extensions(kind, name, enabled)` with `(kind, name)` as the primary key |
| Default | No row means enabled. A row whose name is not in the registry is ignored |
| Change | superadmin API with an audit record. Other api replicas receive it through NOTIFY |
| List | A disabled entity extension is left out. A superadmin sees all of them with the enabled state |
| Write | Creating a row with a disabled entity extension or changing to one gets 400 |
| Existing row | Stays, and the behavior of its entity extension (registry rescan, authentication hook) is skipped. The response shows it as disabled |
| An entity extension that cannot be disabled | A request to disable it gets 400 |

Rejected: a column and a CHECK per shape for built-in entity extensions and a `plugin` column for plugins. Validation and the API come in two sets, and moving a built-in entity extension to a plugin changes the columns (the CSI migration of Kubernetes in-tree volumes).

Rejected: keeping the registration in a DB table. When api replicas run different deployed versions, they overwrite each other's registration.

Rejected: allow and block lists in the config file (the `allowlist` and `blocklist` of the main plugin loader). A change needs every replica's file edited and a restart, and cannot be made from the UI.

### DB schema

![Common columns, settings, secret](BEP-1096/columns.svg)

A value used to filter, sort, group, keep unique or reference is a normal column, and a value only the entity extension code reads is in `settings jsonb`. Only an entity with a secret-taking entity extension has a `secret text` column, and no jsonb holds secrets. The DB does not check the entity extension name or the shape of `settings`.

| Value | Where |
|---|---|
| Used to filter, sort, group or keep unique | A normal column. A common column when several entity extensions use it |
| References another entity | An FK column, never in jsonb (`migrations/AGENTS.md`) |
| Entity extension name | `varchar NOT NULL` with the existing name (`type`, `driver`), not a generated column |
| Read only by the entity extension code | `settings jsonb NOT NULL DEFAULT '{}'`, a CHECK for an object and a size limit (8KB). No state, observed or frequently changing value |
| Secret | `secret text NULL`. A credential entity when its lifetime differs from the server information |
| Several entity extension slots | `<slot>` and `<slot>_settings` per slot (`scheduler`, `agent_selector`) |
| Query keys | One `jsonb_path_ops` GIN index on `settings` |

| Entity kinds that follow these rules | Entity extensions |
|---|---|
| container registry | docker, harbor, gitlab, github, ecr and others |
| artifact registry | huggingface, reservoir |
| storage | object storage, vfs, storage proxy volume |
| notification channel, idle checker | webhook, email. session lifetime, network, utilization |
| deployment strategy | rolling, blue green |
| authentication provider, authentication hook | local password, OIDC, SAML, LDAP, webhook. A hook has the call point and the order as common columns |
| scheduling profile | scheduler, agent selector (BEP-1098) |

Rejected: a 1:1 table per entity extension (the artifact registry of main). Each new entity extension adds a table and a join, and a plugin entity extension cannot create a table.

### Writes and reads

![Writes and reads of settings and secret](BEP-1096/readwrite.svg)

On write, the API validates `settings` and `secret` through the entity extension and only the store writes, and the store encrypts the whole entity extension `secret` struct as JSON in the BEP-1065 format. On read, the store picks the struct by the entity extension name and decodes it, an unknown field is an error, and only the store function of the operation that uses `secret` decrypts it. A jsonb column with one fixed shape gets a Go struct through a sqlc override.

| Item | Rule |
|---|---|
| Update | `settings` is replaced whole. For `secret` the store decrypts, merges and encrypts |
| A field missing from `secret` | Keeps the stored value. `null` deletes it |
| A row without its entity extension | When a plugin is removed the row stays and the response shows no entity extension |
| Audit record | The values of `settings`, only the changed field names of `secret` |
| Existing plaintext | The migration moves it as unmarked plaintext and BEP-1065 re-encryption converts it |
| Shape change | A DB test that decodes every row into the entity extension struct after the migration |
| Change propagation | Each api replica receives the change through NOTIFY and rebuilds the entity extension instance |

Rejected: a shared `secrets` table with a row per key (Grafana unified secrets). No owner FK is possible and an update changes several rows together.

### API

![Entity extension list and settings conditions](BEP-1096/api.svg)

The entity extension name is a string field, `settings` is a GraphQL `JSON` scalar (objects only) and a REST `type: object`, and `secret` is input only while the response has the names of the filled fields, `secretFields`. Each entity API returns the entity extension list of its kind with the entity extension names, whether each is built in, the enabled state and the JSON Schemas of `settings` and `secret`, the WebUI builds its input forms from them, and no common list API spans entity kinds. A `settings` condition accepts only equality on query keys, which the search frame converts to `settings @> '{"<key>": <value>}'`, and sorting and pagination use common columns only.

| Query | Rule |
|---|---|
| Equality, one of a list | Declared query keys only. The GIN index narrows the candidate rows |
| Range, partial match, sort, group | Common columns. A key of a built-in entity extension is promoted to a common or generated column |
| Pagination | A cursor on a common column order and the id. GIN gives no order |
| Undeclared key | 400 |
| Several keys | AND. Without a name condition, rows of every entity extension that declares the key match |
| `secret` | Never used in a condition or a sort |

Rejected: a search table that spreads the declared keys (Backstage catalog). Every write rewrites as many rows as keys, and no requirement sorts by a value of one entity extension.

## Impact

- WebUI: builds the input fields of each entity extension from the JSON Schema of the entity extension list.
- API: the entity extension name field changes from a GraphQL enum to a string.
- BEP-1088: the selection and values of entity extensions move from the config file to the DB.
- Operators: can disable a default entity extension through the superadmin API.
- Authentication: superadmin local password login cannot be disabled, and TOTP is a policy, not an entity extension.
- Operations SQL: SQL that searches by a value inside `settings` uses `@>`.

## Implementation Order

1. Foundation: typed jsonb, the registry and validation, query keys, `secret`, enabling and disabling
2. container registry: credential split and secret migration, `extra` to `settings`, the entity extension list
3. Other entities: one entity at a time, adding the path that receives a plugin JSON Schema for kinds with plugins

## References

- [BEP-1065](BEP-1065-encrypted-secret-key-storage.md): the storage format of secrets and key providers
- [BEP-1085 DB and API](BEP-1085/db-api.md): the store, sqlc and the search frame
- [BEP-1087](BEP-1087-v2-worker.md): jsonb of observed values
- [BEP-1088](BEP-1088-v2-extension-points.md): how plugins run
- [BEP-1093](BEP-1093-v2-credentials.md): v2 credentials
