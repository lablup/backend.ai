---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-11-26
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 Development

## Goals

Develop the Go replacements of the manager, agent and storage proxy on the long-lived branch `v2`, and land them on `main` at once when the replacement is complete.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| goose and DB schema | No goose runner (`go.mod`) | goose runs migrations and 0001 (the alembic head) is the first migration | BAI-1699 |
| PR gate | No PR block on DB tests (`.github/workflows/ci.yml`) | DB tests block a PR | BAI-1700 |
| Same-standard check | No API contract test passes on the Go version (`tests/integration/`) | The same contract test passes on the Python and Go versions | BAI-1012 |
| WebUI compatibility check | No tool shows whether the Go schema breaks the WebUI (`tools/apischema`) | The WebUI `v2` branch compiles with relay-compiler against the Go schema | BAI-1704, BAI-1012 |
| Transition and release | No `v2` → `main` transition procedure or preview release procedure (`.github/workflows/release.yml`) | `v2` passes the verification and transition stage and lands as one merge commit, and the stable version is released after the preview runs | (issue TBD) |

## Non-goals

- Kernel entrypoint: BEP-1090. Accelerator plugins: BEP-1091. App access: BEP-1092.
- webserver: its functions move to the Manager api and the WebUI static container. BEP-1084 covers it.
- client, CLI: a Go CLI and an OpenAPI-generated client are built new. A separate Epic runs them in parallel.
- account manager: outside the first release.
- Remote Kubernetes clusters: outside the first release.
- Go code structure (layers, assembly, DB access, test rules): BEP-1085 v2 Go Code Structure (BAI-1220).

## Design

### Branch and `main` freeze

![Branch and main freeze](BEP-1083/branch-freeze.svg)

`main` accepts only bug fixes and is not synchronized to `v2`. `v2` lands on `main` as one merge commit when the replacement is complete. A bug fix PR that changes the manager, agent or storage proxy carries the label `require:v2-port`, and the same fix is applied to the Go code on `v2`.

| Item | Rule |
|---|---|
| Python feature development | Stopped |
| alembic migration | Stopped. CI rejects a new alembic migration file in a PR to `main` |
| Bug fix | Allowed. The label `require:v2-port` when it changes the manager, agent or storage proxy |
| Bug fix that needs a schema change | The label `allow:alembic-migration` after user approval. The same change is added to the `v2` goose migrations |

### `v2` scope, build and DB schema

![v2 scope, build and DB schema](BEP-1083/v2-scope.svg)

`v2` holds no Python. Build, code generation, lint and tests use go tools, and the tool versions are pinned by the tool directive of `go.mod`.

| Item | Content |
|---|---|
| Removed | `src/`, the Python tests, scripts and tools, Pants and the Python build files, the Python service Docker images, the component configurations, `fixtures/`, `docs/` |
| Kept | `seeds/`, `proposals/`, `glossary/`, the changelog history, the observability configurations, `docker-compose.halfstack-main.yml`, the API contract files in `api/legacy/` |
| Repository root | `go.mod` (module `github.com/lablup/backend.ai`), `cmd/`, `internal/`, `api/`, `migrations/` |
| CI | `v2` has only Go jobs. CI fails when a `.py` file, `pants.toml`, `BUILD` or `pyproject.toml` reappears |
| PR gate | DB tests block a PR. `tests/integration/` runs as a separate job. The test cache is saved only on a main push and a PR only restores it. `-trimpath` is fixed |

| DB schema | Rule |
|---|---|
| First migration | `0001_initial_schema.sql` is the alembic head when `v2` is created |
| File format | 0001 is converted once to the goose format (`-- +goose Up`) before the first v2 release. 0001 is not modified afterwards |
| Numbering | The number in the file name (`0001_`) is the goose version. A schema change is a new file |
| Runner | goose runs the migrations in the embed FS |
| Upgrade | `migrate schema` and `migrate import` belong to the verification and transition stage |

### Work order and WebUI compatibility

![Work order and WebUI compatibility](BEP-1083/work-stages.svg)

A language-independent API contract test checks the Python and Go versions against the same standard.

| Stage | Content | Done when |
|---|---|---|
| 1. Foundation | BEP-1084, this BEP revision, initial setup | One entity passes REST, GQL, service, store, migration, the 4 test kinds, depguard (BEP-1085) and the PR gate |
| 2. Whole API | Move every entity onto the frame of the foundation stage. The api records the intent in the DB (including the event and authentication frames) | The WebUI `v2` branch compiles with relay-compiler against the Go schema, and the API rows of the scenarios pass |
| 3. Worker attachment | On the worker frame, one reconciler at a time (runtime: fake → Kubernetes → bare-metal), reporter, Storage Proxy. SSO and TOTP run separately in BEP-1101 (BAI-2489). The Go CLI runs in parallel in a separate Epic | The scenario rows of each reconciler pass |
| 4. Verification and transition | All scenarios (`tests/integration/`), load, `migrate`, Helm chart, documents, `v2` → `main` transition | All scenarios and the upgrade scenario pass, and `v2` lands on `main` as a merge commit |

Go provides only the v2 API, and the checks below verify WebUI compatibility.

| Item | Rule |
|---|---|
| Schema source | The schema of every entity is declared at once, and then the Story of each entity implements its resolvers and handlers. A schema source is written anew, following the standard operation names and shapes of BEP-1086. GQL names carry no `V2` suffix. A REST path with no handler returns 404, a GQL field with no resolver answers not-implemented, and no code is generated from the legacy files |
| Legacy schema | The snapshot is split once into per-entity files under `api/legacy/`. The schema declaration deletes the legacy files of the entities it replaces and re-points the remaining legacy references to the new types. The original snapshot files stay as the diff baseline |
| Schema diff check | `apischema compat` compares the schema merged from the new schema and the remaining legacy files with the original snapshot and prints the breaking changes. It is a report and exits 0 |
| `relay-compiler` check | `scripts/check-webui-relay.sh` runs the `relay-compiler` of the WebUI `v2` branch against the merged GQL schema. The WebUI `v2` branch is cut from the latest main |
| Status values and deprecated items | The old status values (`status`, `isActive`) and the deprecated fields and operations, including the name-based deprecated mutations, are not in the new schema. Each is printed as a breaking change and becomes a work item of the WebUI epic |
| Breaking change | A schema change records the diff output and the relay-compiler result in its body and adds one work item to the WebUI epic per breaking change. The WebUI is fixed on its `v2` branch, with pull requests whose base is `v2` |
| WebUI screens | The views are not changed first; only the broken places are fixed |

### Transition procedure and release

![Transition procedure and release](BEP-1083/switch-over.svg)

The transition follows the order below, and merge and release are separate.

| Order | Work |
|---|---|
| 1 | Freeze `main` briefly |
| 2 | Merge `main` into the transition branch. Resolve modify/delete conflicts as deletions, and delete again the directories that reappeared through files `main` newly added |
| 3 | Cross-check the Go ports of bug fixes (`require:v2-port`) against the conflict list |
| 4 | Create the `v2` → `main` PR and merge it with a merge commit |
| 5 | The stable version is released after the preview runs. LTS stays with the Python release branches |

## Impact

- WebUI developers: fix each breaking change that a schema change added to the WebUI epic on the WebUI `v2` branch.
- Operators: the schema change tool changes from alembic to goose.

## Implementation Order

1. goose (foundation stage): goose runs migrations and 0001 is the first migration (BAI-1699)
2. PR gate (foundation stage): DB tests block a PR (BAI-1700)
3. WebUI compatibility check (foundation stage): the schema diff report and the `relay-compiler` run work (BAI-1704)
4. Whole API stage: the WebUI `v2` branch compiles with `relay-compiler` against the Go schema (BAI-1012)
5. Worker attachment stage: reconcilers pass scenario rows (BAI-1013). SSO and TOTP run separately in BEP-1101 (BAI-2489)
6. Storage Proxy (worker attachment stage): the scenario rows pass (BAI-1014)
7. Verification and transition stage: all scenarios pass, then `v2` lands on `main` (issue TBD)

## References

- BEP-1084 v2 Architecture, BEP-1085 v2 Go Code Structure (BAI-1220)
- BAI-1685: the issue that wrote this BEP
