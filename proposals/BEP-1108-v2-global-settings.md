---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-12-30
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 Global Settings

## Goals

A superadmin changes values that apply to the whole installation through the API, and they apply without a server restart. The first value is the longest expiry of access tokens in days.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| Read and update global settings | Done. The table, the read API and the update API (`migrations/0155_global_settings.sql`, `api/graphql/global-settings.graphqls`) | A superadmin updates them and a logged-in user reads them | BAI-3472 |
| Apply without a restart | Done. The read API reads the DB on each request and the issue of an access token in its transaction (`internal/store/common/globalsettings`) | Operations that start after an update use the new value on every server | BAI-3472 |
| Longest expiry of access tokens | Done. An issue rejects an expiry beyond the stored maximum (`internal/store/api/ingressaccesstoken/write.go`) | An issue with an expiry beyond the stored maximum is rejected | BAI-3472 |
| Change record | Done. The audit log records a success, a refusal and a failure of an update (`internal/store/api/globalsettings`) | The audit log shows who made an update and what value was set | BAI-3472 |

## Non-goals

- Values of the server configuration (flags, environment variables): they do not move to the DB.
- Values that differ per domain or project: each entity handles them, as resource policies do.
- The longest expiry of personal tokens: the 365 days of BEP-1093 stay.
- Shortening the expiry of issued tokens, deleting them in bulk, and listing all tokens: not covered.
- The expiry limit of access tokens moved from v2 deployment tokens: the migration of BEP-1092 covers it.
- Caching and change notification of values read per request: decided when such a value is added.
- A history of the previous values: the audit log is used.

## Design

### Scope of global settings

![Where global settings and other values live](BEP-1108/scope.svg)

A global setting has one value for the whole installation, a superadmin updates it during operation and the server reads it from the DB. The first one is the longest expiry of ingress access tokens (BEP-1092) in days, and each next one adds a column and an API field. A secret and a value to be hidden from ordinary users are not global settings.

| Not a global setting | Where it lives | Reason |
|---|---|---|
| DB, listen, public URL, trusted origin, encryption key | Server flags, environment variables (`internal/manager/app/main.go`) | Needed at server start, or a secret |
| Periods, batch, concurrency, wait times | `Options` defaults (`internal/worker/app/app.go`, `internal/reconcile/`) | They tune server load and behavior |
| Longest expiry of personal tokens, login session lifetime | `internal/domain/usertoken/format.go`, `internal/domain/login/options.go` | Authentication rules of BEP-1093 |
| Retention periods, client IP masking, entity extension enablement | Their own tables | Each target has a row and an API |
| Resource limits | Resource policies | They differ per target |
| App config | `app_config_fragments` | JSON per scope that server behavior does not read (`internal/domain/appconfig/`) |

### Storage, read and update

![Reading and updating global settings](BEP-1108/api.svg)

A global setting is neither an entity nor a field and has no permission type, like `entity_extension` of BEP-1102. The groups and relations of the architecture guide do not change, and records and settings (`record`) gain one settings table. The value before an update is read from the previous successful record in the audit log.

| Item | Content |
|---|---|
| Storage | One row of `global_settings`, a `NOT NULL` column with a default and a `CHECK` per value. A migration makes the row; no API creates or deletes rows |
| First column | `max_access_token_lifetime_days` integer, default 365, from 1 to 3650. `updated_at` |
| GraphQL | `globalSettings: GlobalSettings!`, `updateGlobalSettings(input: UpdateGlobalSettingsInput!): GlobalSettings!`. Fields `maxAccessTokenLifetimeDays`, `updatedAt`. An omitted input value is kept |
| REST | `GET /v2/global-settings`, `PATCH /v2/global-settings` |
| Permission | Every logged-in user reads, a superadmin updates |
| Rejection | An out-of-range value is 400 by input validation and the DB rejects it with `CHECK`. An update by a non-superadmin is 403 |
| Change record | `update_global_settings` in the audit log, with the input values in the description. Success, denial and failure are recorded; reads are not |

### When values are read

![When an updated value is read](BEP-1108/read.svg)

The api server and the worker do not keep global settings in memory, and read them in the transaction of the operation that uses them. A read after the update commits gets the new value on any server, so there is no restart, `NOTIFY` or periodic reload. An operation running at the same time as the update may use the previous value.

| Reader | When it reads |
|---|---|
| Access token issue of the api server | In the issue transaction |
| Global settings read API | Per request |
| worker | In the transaction of a task that uses a value. No task uses the longest expiry |
| WebUI | When a screen that uses the value opens |

### Longest expiry of access tokens

![Access token issue and the longest expiry](BEP-1108/token.svg)

An issue uses the stored maximum instead of the server constant of 365 days. Lowering the maximum keeps the expiry of issued tokens, and a token to be blocked at once is purged. The screens of ordinary users take `maxAccessTokenLifetimeDays` of `globalSettings` as the upper bound of the expiry input.

| Case | Result |
|---|---|
| Issue with an expiry | A time later than the maximum days from now is 400 |
| Issue without an expiry | The shorter of 90 days and the maximum |
| Maximum lowered or raised | The expiry of existing tokens does not change; it applies to later issues |
| Token a deployment group issued | It has no expiry and the maximum does not apply (BEP-1092) |

## Impact

- API: a read and an update of global settings are added, and the schema descriptions of token expiry change.
- Compatibility: the default is 365 days, so issue results are the same until the value is updated.
- Permission: the permission types, default roles and permission graph do not change.
- WebUI: it reads the upper bound of the expiry input and adds a settings screen for superadmins.
- Performance: an access token issue reads one more row.
- BEP-1092: this BEP defines the global value of the longest expiry.

## Implementation Order

1. Storage and read (issue TBD): `global_settings` and the read API. A logged-in user reads it
2. Update (after 1, issue TBD): update API, validation, audit record. Resolves the update and change record goals
3. Access tokens (after 1, issue TBD): an issue uses the stored maximum. Resolves the token and no-restart goals
4. WebUI (after 2 and 3, issue TBD): the settings screen and the upper bound of the expiry input

## References

- [BEP-1092](BEP-1092-v2-app-access.md): access tokens
- [BEP-1093](BEP-1093-v2-credentials.md): personal tokens and authentication
- [BEP-1102](BEP-1102-v2-permission-model.md): permission types
- [v2 architecture guide](../docs/architecture/KNOWLEDGE.md)
