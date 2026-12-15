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
scope: layers, entity packages, binaries and contracts, assembly, dependency rules, code generation and schema sources, DB query packages of the api and the worker, test standards of the v2 Go code
detail-docs: [layers.md, db-api.md, tests-ci.md]
key-constraints: [implementation imports are allowed only in assembly and app, entity packages do not import each other, components import only contract, dynamic api reads go through the search frame, depguard checks the dependency direction between layers, tokens, cookie sessions and permission decisions of authentication are implemented in the whole API stage]
phases: 6
-->

# v2 Go Code Structure

## Goals

The v2 Go code works by the layers, code generation, DB access and test standards.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| Packages and layer structure | No layer structure (`internal/` has only `doc.go`, `dbtest` and `example`) | depguard rejects an import that violates the layer rules | BAI-1698 |
| Code generation from declarations | No `go:generate` target (`internal/`) | gqlgen and oapi-codegen generate the `gen/` packages from the schema sources (`api/`), and GQL and REST work | BAI-1703 (same issue as the test frame) |
| DB access and configuration | No dynamic query frame, sqlc generated code or configuration assembly (`internal/example`) | The stores work with the dynamic query frame for the api and sqlc static SQL for the worker, and a server is assembled by Options → Complete → New | BAI-1701, BAI-1702 |
| Test kinds and standards | No per-layer helpers or fakes (`internal/dbtest`) | Tests run with per-layer helpers and `runtime/fake` | BAI-1703 (same issue as API code generation) |
| Entity porting criteria | No criteria (`internal/store/postgres/service/` has only the domain store) | An entity porting PR follows the porting criteria table of the Design section, and an operation absent from the table is added first as foundation work | BAI-1686 |

## Non-goals

- Audit records, guard, scope search, page, partial bulk, error format and logging: BEP-1086 covers them.
- Worker internals (lease, wake-up, reconciler): BEP-1087 covers them.
- The type contents of contracts: BEP-1089. The Storage Proxy binary: a v2 Storage Proxy BEP covers it.
- Auth tokens, cookie sessions, permission decisions: whole API stage (BAI-1012); SSO and TOTP: worker attachment stage.
- Migration file format and runner, WebUI compatibility check, PR gate: BEP-1083 covers them.
- State model and the history record of intent changes: BEP-1084 covers them.
- Integration of `tests/integration/` and scenario execution: scenario integration (BAI-1157) covers it.

## Documents

| Document | Content |
|---|---|
| [Layers and assembly](./BEP-1085/layers.md) | interface placement, prohibited list, configuration (Options → Complete → New), binaries and contract |
| [DB access and API generation](./BEP-1085/db-api.md) | Query methods and store packages, enforcement and checks, gqlgen and oapi-codegen, schema sources |
| [Tests and CI](./BEP-1085/tests-ci.md) | Test kinds, per-layer fakes and helpers |

## Design

### Layers, assembly packages and dependency rules

![Layers and assembly packages of the v2 Go code](BEP-1085/go-layers.svg)

Each binary has an assembly package `app` and each entity an `assembly`, and implementation imports are allowed only in these two packages. depguard checks the dependency direction between layers and lint rejects a violating import; `_test.go` is additionally allowed only the implementations the test needs, entity packages do not import each other, and components import only `contract`.

| Layer package (under `internal/`) | Role | Interfaces it defines | May depend on |
|---|---|---|---|
| `domain/<entity>` | Entity types and pure rules (read in the store, compute in a domain function, write in the store). A value the DB default filled is resolved at create time and stored | None | None |
| `api` | `rest/<tag>`, `graphql`. Request conversion and response. Generated code in `gen/` | The operation interface (the store implements it), authentication | `domain` |
| `store/postgres` | Runs one operation as one transaction (permission decision, guard, write, graph, audit record, intent record, NOTIFY). Split by the name of the layer that uses it | None | `domain` |
| `service/<entity>` (optional) | Exists only when a synchronous external call appears. None in the first scope | Store | `domain` |
| `reconcile` | The reconcilers of the worker | Runtime, Store | `domain` |
| `runtime` | Runtime implementations (including `runtime/fake`) | None | `domain` |
| `contract/<contract>` | Request and report types between components | None | `domain` |

| Assembly package | Role | May depend on | May be imported by |
|---|---|---|---|
| `cmd/<binary>` | One per binary. Holds only `main`. Calls `app` | `app` | None |
| `internal/<binary>/app` | Binary assembly, runtime implementation choice | Implementations, `assembly`, the gqlgen exec package | `cmd`, `tests/integration` |
| `internal/assembly/<entity>` | Assembles the components of an entity | `domain`, `api`, `store/postgres` | `app` |
| `tests/integration` | Tests run against the assembled server | `app` | None |

Rejected alternative: assembly in main, since `package main` cannot be imported and integration tests could not reuse the same assembly.

### Entity porting criteria

![Order of porting one entity](BEP-1085/entity-port.svg)

A PR that ports one main entity to v2 uses the store structure that the domain pilot (BAI-1703) built. An entity that needs an operation shape, a decision or a graph operation the structure lacks does not build it in that PR: the foundation work adds the feature first, then the entity is ported, and entity links held in arrays and JSONB and the values to move to the resource policy are moved separately.

| Operation item | Criterion | When it does not fit |
|---|---|---|
| ops spec | Pick the `ops` spec by the row kind (entity, field, nested field, dangling field, relation) | A table with no v2 spec in main is classified as owned by its deleter, and the PR states the grounds |
| Operation shape | One operation is one `operate` function. A store method does not call `Gate` or the audit directly | A shape absent from `operate` is added first as foundation work |
| Permission decision | The per-shape decision of `rbacstore.Gate`, with the same result as the main validator | A decision different from main is added to `Gate` first as foundation work |
| Audit record | `operate` records every write. `ActionName` is the same value as main | An operation with no action in main is named by the `<action>_<entity>` rule |
| Read location | `ReadPrimary` by default. `ReadStandby` only for the reads BEP-1094 puts on standby | A read absent from BEP-1094 goes to primary |
| Write location | `operate` records it after commit. The permission graph changes only through `graph.Writer` functions | None |
| Lookup key | Takes only an id. A name is found with the name filter of search | None |

| Data item | Criterion | When it does not fit |
|---|---|---|
| State | A reversible resource has `state` and the purge request `desired_state`, and an executing entity uses the per-entity values of BEP-1095 | An entity absent from the BEP-1095 table gets its values decided in BEP-1095 first |
| Deletion | The api changes `state` for soft delete and restore, and purge only records the request. The worker cleans up | An entity with no soft delete in main has only the purge request |
| history | Only a state change is written to `transition_history` and read through history search. There is no per-entity history read | A per-entity history table is a copy target of BEP-1095 |
| Entity link | An FK column or a relation table (`migrations/AGENTS.md`). The relation operations are link, unlink, enable and disable and ask the permission on both ends | An id or a name in an array or JSONB moves to a relation table before porting |
| Resource value | An entity keeps only the values of its own nature | A resource value column stays in the table and the resource policy migration moves it |
| API schema | The schema declaration deletes the files of the entities it replaces in `api/legacy/` | None |
| PR unit | One foundation feature and one entity are one PR each | When one entity is large, split it by operation shape |

Rejected alternative: the entity PR adds the operation shapes it needs, so the same shape ends up built differently per entity.

## Impact

- `v2` contributors: an import that violates the layer rules is rejected by lint.
- To confirm in the pilot: the entity package that owns relation queries (nested filters, relation operations, DataLoader)
- To confirm in the pilot: per-entity schema files of gqlgen, root resolver composition, models_gen conflicts
- To confirm in the pilot: size of generated types and domain conversion code (autobind or a conversion generator)
- To confirm in the pilot: oapi-codegen generation per tag and common components references
- To confirm in the pilot: the comparison of the merged schema with the snapshot
- To confirm in the pilot: the number of depguard rules and how they are managed

## Implementation Order

1. depguard rules: reject an import that violates the layer rules (BAI-1698)
2. Assembly skeleton: assemble a server by Options → Complete → New (BAI-1701)
3. DB access: the stores work with the api dynamic query frame and the worker sqlc static SQL (BAI-1702)
4. Schema split tool (BAI-1829): split the snapshot once into `api/legacy/`, then validate the merged schema
5. Pilot entity: GQL and REST work, the 4 test kinds pass, the six Impact pilot items are done (BAI-1703)
6. Entity porting: add the foundation work first, then port each entity in one PR that follows the porting criteria table

## References

- BEP-1084 v2 Architecture
- BEP-1083 v2 Development
- Go Code Review Comments, Google Go Style Guide: interface placement
