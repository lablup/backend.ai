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
phases: 5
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

## References

- BEP-1084 v2 Architecture
- BEP-1083 v2 Development
- Go Code Review Comments, Google Go Style Guide: interface placement
