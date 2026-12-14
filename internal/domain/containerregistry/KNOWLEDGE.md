---
name: container-registry-entity-extension-settings
type: decision-table
description: "Container registry entity extensions (docker, harbor, harbor2, github, gitlab, ecr, ecr-public, local, ocp): common columns and settings, namespace rule per entity extension, credential, webhook secret hash, move rules of main rows, legacy API names"
scope: internal/domain/containerregistry
keywords: [container registry, entity extension, settings, namespace, credentials, webhook_secret_hash, owner_kind, Spec, VerifyWebhook, secretcol, ecr-public]
sources:
  - migrations/0012_container_registry_extensions.sql
  - internal/domain/containerregistry
  - internal/manager/app/registries.go
  - internal/store/common/secretcol
  - api/graphql/container_registry.graphqls
  - proposals/BEP-1096-v2-pluggable-implementations.md
generated:
  by: claude-code/sonnet-5.5
  at: 2026-12-13
status: stable
---

# Settings and credentials of the container registry entity extensions

A container registry differs per entity extension (docker, harbor, github, ecr) in its values and rules. This package holds the decisions made when BEP-1096 was first applied to the container registry. Follow the same decisions when moving the entity extensions of another entity.

## Common values are columns and values only the entity extension reads are `settings`

| Column | Meaning |
|---|---|
| `url`, `registry_name`, `ssl_verify`, `is_global` | Values every entity extension uses |
| `type` | The entity extension name. `varchar NOT NULL` with no default. The DB checks neither the name nor the shape of `settings` |
| `namespace` | The scope that selects images (`project` in main). Nullable. `(registry_name, namespace)` is unique with `NULLS NOT DISTINCT` |
| `settings` | Values only the entity extension reads. `jsonb NOT NULL DEFAULT '{}'`, the object and 8KB CHECKs and one `jsonb_path_ops` GIN index |
| `credential_id` | FK to the credential. `NULL` is anonymous access |
| `webhook_secret_hash` | SHA-256 hash of the webhook secret. `bytea NULL` with a 32-byte CHECK |

- A registry has no `secret` column and no `username`, `password`, `extra` or `project`.
- Whether `namespace` is required and which values it accepts is decided by the validation of the entity extension. `harbor`, `harbor2`, `github`, `gitlab`, `ecr`, `ecr-public`, `docker` and `ocp` require it, and `local` rejects a value. An empty string is not "no value" (send `null`).
- The registry API shows `secretFields`, the secret fields of the entity extension. A container registry entity extension takes no `secret`, so it is empty. The login is the credential.

## The login is a credential

| Type | `principal` | `secret` | Used by |
|---|---|---|---|
| `basic` | username | password | `docker`, `harbor`, `harbor2`, `ocp` |
| `token` | account name (may be empty) | access token | `github`, `gitlab` |
| `aws_key` | access key | secret access key | `ecr`, `ecr-public` |

- The `credentials` table has `type`, `principal` and `secret text`. `secret` is in the BEP-1065 format (`bai-enc:1:...`), compatible with main. The aad is `credentials.secret`, and `internal/store/common/secretcol` writes and reads it.
- An entity extension takes one of the types above, and every entity extension accepts an anonymous registry with no credential. `local` takes no credential.
- A credential in use cannot be deleted (`ON DELETE RESTRICT`).

## Each entity extension has its own settings, query keys and namespace rule

| Entity extension | `settings` | Query keys | Credential | Namespace match | Webhook |
|---|---|---|---|---|---|
| `docker` | none | none | `basic` | prefix (one declaration). Docker Hub: main lists the repositories of the username, and the migration copies it into the namespace | none |
| `harbor` (API v1) | none | none | `basic` | exact, format `^[a-z0-9]+(?:[._-][a-z0-9]+)*$`, at most 255 bytes | none |
| `harbor2` | none | none | `basic` | same as `harbor` | receives. Supports quota management |
| `github` | `owner_kind` (`users`, `orgs`), required | `owner_kind` | `token` | exact (owner) | none |
| `gitlab` | `api_endpoint`, required (an http or https URL) | none | `token` | exact (project path) | none |
| `ecr` | `region`, optional | `region` | `aws_key` | prefix (repository prefix) | none |
| `ecr-public` | `region`, optional | `region` | `aws_key` | exact (registry alias) | none |
| `local` | none | none | none | no namespace | none |
| `ocp` | none | none | `basic` | prefix | none |

- `ecr` and `ecr-public` register one settings shape under two names. Only the match differs.
- `harbor` (API v1) stays an entity extension because rows may still use it. Removal is decided after checking the usage.
- The `extra.entity_type` of main is renamed `owner_kind`, because it collides with the entity type of v2 RBAC.
- `Register` (`extensions.go`) declares the entity extensions, `internal/manager/app` registers them on the `entityext.Registry` of the container registry and loads the enabled states, and `Validate` checks a write. `Spec` is the data of an entity extension: the credential type, the namespace rule and whether it receives webhooks.
- An entity extension an operator disabled is left out of the list and a new registry cannot use it. Existing rows stay.

## The webhook secret is stored only as a hash

- Only `harbor2` receives webhooks. Main compared the plaintext `extra.webhook_auth_header` with the request header.
- v2 follows the rule of the BEP-1093 token. Backend.AI generates a 256-bit random value, shows it once and keeps only its SHA-256 hash in `webhook_secret_hash`. The operator enters the value in harbor.
- The check compares the SHA-256 of the request value in constant time (`VerifyWebhook`). A registry without a hash and an empty value are both rejected.
- Issuing again replaces the value. Issuing for an entity extension that receives no webhook is rejected by the API.

## Rows of main move by fixed rules

`migrations/0012_container_registry_extensions.sql` moves them in one transaction. A failure changes nothing.

| main | v2 |
|---|---|
| `project` | `namespace`. An empty string becomes `NULL` |
| An empty `project` of Docker Hub (a `docker` row on a `*.docker.io` host) | The `username` becomes the `namespace`. Main listed by the username of the credential |
| `username` and `password`, with a `password` | One credential: `token` for `github` and `gitlab`, `basic` otherwise. The value moves as unmarked plaintext and the BEP-1065 re-encryption converts it |
| A `username` without a `password` | Left anonymous: it is not a login |
| A `username` or a `password` of `ecr` and `ecr-public` (with or without the AWS keys) | The migration fails and names the registry. Main sends this login in the scan (`container_registry/base.py:213-218`, `387-392`). The login in v2 is the one AWS key pair of `extra` |
| A `project` of `local` | The migration fails and names the registry. Main uses the `project` in the image name (`container_registry/base.py:293-317`, `ImageRef.from_image_str` of `common/docker.py`). `local` takes no namespace in v2 |
| A `username` and a `password` of `local` | Dropped. The `local` registry of main does not use them (`prepare_client_session` and `_scan_image` of `container_registry/local.py`) |
| `extra.access_key` and `extra.secret_access_key` of `ecr` and `ecr-public` | A credential (`aws_key`). Only one of them fails the migration |
| `extra.region`, `extra.entity_type`, `extra.api_endpoint` | `region`, `owner_kind`, `api_endpoint` of `settings`. Only the keys the entity extension uses move; a key of an entity extension that main does not read it for is dropped |
| `extra.webhook_auth_header` of `harbor2` | SHA-256 hash in `webhook_secret_hash` |
| Any other `extra` key, a value that is not a string, an `extra` that is not an object | The migration fails and names the registry and the key |
| The same `(registry_name, namespace)` | The migration fails and lists the duplicates |

## The legacy API keeps only the old names

| Legacy | v2 |
|---|---|
| `project` | `namespace` |
| `type` enum (`ECR_PUBLIC`) | The string `type` (`ecr-public`) |
| `username`, `password`, `extra` | The credential `credentialId` refers to, and `settings` |
| `extra.entity_type` | `settings.owner_kind` |
