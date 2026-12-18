---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-12-02
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

<!-- context-for-ai
type: master-bep
scope: Package placement of the v2 Go API, compatibility with the existing REST and GQL, standard operations, error format, scope, events, auth frame
detail-docs: [operations.md, bulk.md, scoped-writes.md, aggregate.md, events.md, auth.md]
key-constraints: [Go serves the v2 API only, the schema source is the per-entity .graphqls in api/graphql/ and the per-tag yaml in api/openapi/ (BEP-1085), the schema source is written anew per entity, api/legacy/ is the snapshot that the compatibility check compares against, no external calls inside a request, parent BEPs are linked and not rewritten]
phases: 6
-->

# v2 API

## Goals

The v2 Go API runs with standard operations, an error format, scope, events and an auth frame that are compatible with the existing REST and GQL schemas.

| Goal | Current | Done when | Issue |
|---|---|---|---|
| Per-entity package placement | No api or store packages (`internal/` holds `doc.go`, `dbtest`, `example`) | One entity answers requests through REST, GQL and store | BAI-1012 |
| Compatibility with the existing REST and GQL | No Go code generated from the schema (`api/legacy/` holds schema files only) | The WebUI `v2` branch compiles with relay-compiler against the generated schema | BAI-1012 |
| Standard operations and bulk | No standard operation implementation (`internal/` holds `doc.go`, `dbtest`, `example`) | One entity provides the 8 standard operations and partial bulk | (issue TBD) |
| Error format and scope | No error codes or scope check (`internal/` holds `doc.go`, `dbtest`, `example`) | REST and GQL respond with the same `error_code` and an empty scope is rejected | (issue TBD) |
| aggregate | The v2 GQL schema has no aggregate field (`api/legacy/graphql/v2-schema.graphql`) | The total of admin and scoped aggregate equals the totalCount of search | (issue TBD) |
| State change reads | No path that reads only the state fields (`internal/` holds `doc.go`, `dbtest`, `example`) | A client polls `nodes(ids)`, bulk get and search to receive state changes | (issue TBD) |
| Auth frame and file token | No auth or token signing (`cmd/` holds `doc.go` only) | Requests work with a personal token and a cookie session, and api issues a signed file token | (issue TBD) |

## Non-goals

- Entity fields per domain and the order of the move: covered by the domain Epics.
- worker, transition functions, deletion lifecycle reconcile: covered by BEP-1087.
- plugin, agent contract, app access: covered by BEP-1088, BEP-1089 and BEP-1092.
- Receiving reports: covered by BEP-1089.
- Token check and upload offset of Storage Proxy: covered by a v2 Storage Proxy BEP to be added later.
- SSO and TOTP implementation and per-method formats: decided in BEP-1101 on top of the authentication frame of this BEP.
- GQL subscription and SSE: v2 has none, and client polling replaces them.

## Document Index

| Document | Content |
|---|---|
| [Standard operations](./BEP-1086/operations.md) | create, get, search, update, soft delete, restore, purge, requested fields, nested filters |
| [bulk](./BEP-1086/bulk.md) | Request, gate and response of partial bulk update, soft delete, restore, purge, bulk get, bulk create and full replace |
| [Scoped writes and relations](./BEP-1086/scoped-writes.md) | bulk writes with a scope, relation operations (link, unlink, enable, disable, bulk included) |
| [aggregate](./BEP-1086/aggregate.md) | Input, response and calculation of admin and scoped aggregate |
| [State change reads](./BEP-1086/events.md) | Period and read location of state polling, rejected alternatives |
| [Auth frame](./BEP-1086/auth.md) | Credentials, permission decision, where login methods attach, file token signing |

## Design

### Package placement

![Package placement and request flow of one entity](BEP-1086/placement.svg)

One entity sits in the layer packages of BEP-1085 as the table below shows. The REST handler and the GQL resolver call the same operation of the operation interface defined by api, and signatures use domain types only. This interface replaces the Adapter that REST and GQL shared in Python, and every operation of the store goes through the gate and the audit record.

| Package (under `internal/`) | Role in this BEP |
|---|---|
| `domain/<entity>` | Entity type, operation input types, pure rules. Read in the store, compute in a domain function, write in the store; a value the DB default filled is resolved at create time and stored |
| `api/rest/<tag>` | handler. Conversion between the generated REST code and domain types |
| `api/graphql/resolver` | Per-entity `<entity>.resolvers.go` (hand-written), passing the selected fields, DataLoader. `api/graphql/gen/` is generated code |
| `store/postgres/service/<entity>` | One operation = one transaction: gate, guard, queries, SELECT of the requested fields, graph write, audit record, state transition and history append. NOTIFY to the worker after the commit. No external calls inside a request |
| `service/<entity>` (optional) | Exists only when a synchronous external call appears. None in the first scope |
| `assembly/<entity>` | Assembly of the components above |

### Compatibility with the existing REST and GQL

![API generated from the schema source and the compatibility check](BEP-1086/compat.svg)

api is generated from the schema source in `api/graphql/` and `api/openapi/`, which is written anew when an entity moves, following the standard operation names and shapes of this BEP, and GQL names carry no `V2` suffix, and this BEP adds aggregate and scoped writes to the schema. The split and deletion rules of the legacy snapshot (Query 240, Mutation 414, Subscription 6 fields of `v2-schema.graphql` and the 503 `/v2` paths of `openapi.json`), the schema diff check and the `relay-compiler` check follow BEP-1083, and Go does not provide the 280 paths outside `/v2`. The Go behavior at five points that match or differ from Python follows the table below.

| Point | Go behavior |
|---|---|
| Empty scope list | Rejected (same as Python). A read without scope is the admin operation only |
| Page mode | offset (`limit`, `offset`) is provided by every entity. Only an entity that needs cursor gets a separate operation (the names in the table of `operations.md`), and an entity that provides cursor also provides offset |
| offset default and totalCount | Same as Python. limit 10, totalCount is computed in the same SQL statement as the page |
| GQL that ignored page arguments | `vfsStorages` and `objectStorages` follow the arguments and become work items of the WebUI epic |
| Source of membership scope | Graph EXISTS over `entity_memberships`. `association_groups_users` is not read |

| Item aligned when an entity moves | Rule |
|---|---|
| Fields | `modifiedAt` becomes `updatedAt`, and the time of an operation is `<operation>At`. Fields are flat, and only values that are null together or have a meaning only together are grouped in an object. A field without a basis in main or a BEP is not added. Unused fields are left out of the new type, and fields to keep are checked one by one in the spec of the entity. The description of a new GQL item is `Added in 27.01.0`. A GQL type and a REST schema with the same name have the same fields, types, required fields and enum values (GQL in camelCase with upper-case enums, REST in snake_case with lower-case enums), and `apischema check` checks it. As exceptions, GQL `fieldId` (and `entityId` of an entity) pairs with REST `id` (uuid), a to-one reference is the REST id `<x>_id`, and the `id` (Relay ID) of a GQL type that implements `Node` is not compared. The merged public schemas drop the code generation directives (`@goTag`, `@goField`) and the generator extension keys (`x-oapi-codegen-*`) |
| State names | The fields of the new API are `desiredState` (read only, null with no request to handle) and `state`, and the enums are `<X>DesiredState` and `<X>State`. The legacy API keeps `status` and serves converted values |
| Existing inactive rows | A domain with `is_active = false` gets `deleted` in `state`, NULL in `desired_state`, and `deleted_at` set to the migration time. No automatic purge |
| Kernel id | A rerun creates a new kernel id (Python sets the same row back to `pending`). The kernel list of a session returns only the current kernels by default |
| Columns that reference a name | Changed to the entity id. Until then, the name of a soft-deleted entity cannot be reused |
| 5 existing history tables | The last 180 days are copied in parts after the start (BEP-1095) |
| Relations with entities not moved yet | Relation operations stay in legacy files and change when that entity moves |

### Error format

![Error code and REST, GQL responses](BEP-1086/error-format.svg)

Errors are of three kinds, entity errors, field errors and system errors, and each has one `error_code`. REST returns the same code as `application/problem+json` (RFC 7807) and GQL as `errors[].extensions.code`. 4xx shows the reason as is, 5xx shows only the title, and an error is logged once at the place where it happens.

| Item | Rule |
|---|---|
| `error_code` | `{domain}_{operation}_{detail}`. Words are joined with hyphens and the underscore is only a separator |
| `domain` | The entity kind for an entity error, `{owner}-{field}` for a field error, `ErrorDomain` for a system error |
| `operation` | An operation name such as create, read, search, update, soft-delete, restore, purge |
| `detail` | A cause name such as bad-request, not-found, conflict, forbidden, unauthorized |
| REST body | `type`, `title`, `error_code`, `msg` (optional), `data` (optional). An input validation error puts a list of `{field, rule, param}` in `data.errors`; `field` is the JSON path (`parts[1].label`) |
| GQL | `extensions.code`. An input validation error puts the same list in `extensions.errors`, with the same code `request_validate_bad-request` as REST. The input value is not in the response or the log |
| Log | trace for 4xx, error for 5xx. A layer that re-raises does not log |

### scope

![Scope input per access form](BEP-1086/scope.svg)

A search by a non-admin requires scope, and scope comes from a per-entity input in the request body (`domain`, `project` and `user` lists, items ORed). An empty list is rejected, naming even one scope the caller cannot see rejects the whole request, and the scope kinds of the input are fixed to the scopes that can own the entity. Names and gates per form follow the table below.

| Form | Path | gate |
|---|---|---|
| admin | `POST /v2/<entity>/search`, GQL `admin` prefix | superadmin |
| scoped | `POST /v2/<entity>/scoped/search`, scope in the body | Per named scope |
| my | `POST /v2/<entity>/my/search`, GQL `my` prefix | Authenticated. The user scope is built from `current_user()` |
| public | `POST /v2/<entity>/public/<operation>` | Every authenticated user. Reads only |

## Impact

- WebUI: two GQL fields that ignored page arguments now follow them and become work items of the WebUI epic.
- SDK, CLI: requests use a personal bearer token instead of the keypair HMAC signature.
- Deletion request: purge accepts only a soft-deleted entity and answers 202 without waiting.
- Storage Proxy: tokens carry a signature of a key per Storage Proxy (BEP-1093) and user and permission claims.
- Operators: state changes are delivered through Postgres reads (client polling) instead of MQ and Valkey.

## Implementation Order

1. Common layer and error format: gate, audit record, guard, error codes and page work on one entity (issue TBD)
2. Standard operations and bulk: the declared schema passes the relay compile (issue TBD)
3. Scoped writes and relation operations: scoped writes, link, unlink, enable, disable and each bulk work (issue TBD)
4. aggregate: admin and scoped aggregate work (issue TBD)
5. State change reads: a query that reads only the state fields works with polling (issue TBD)
6. Auth frame and file token: personal token, cookie session and signed token work (issue TBD)

## References

- [BEP-1084 v2 Architecture](BEP-1084-v2-architecture.md)
- [BEP-1085 v2 Go Code Structure](BEP-1085-v2-go-code.md)
- [BEP-1083 v2 Development](BEP-1083-v2-development.md)
- [BEP-1060 Nested Filters](BEP-1060-v2-connection-type-nested-filters.md)
- [BEP-1069 Deletion Lifecycle](BEP-1069-entity-lifecycle-deletion.md)
- [BEP-1075 Relation Operations](BEP-1075-entity-relation-operations.md)
- [BEP-1080 aggregate](BEP-1080-aggregate-ops.md)
- [BEP-1082 Requested Field Read](BEP-1082-requested-field-read.md)
- BAI-1012 Epic: BEP and common foundation of the v2 API
