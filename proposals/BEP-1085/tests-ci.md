<!-- context-for-ai
type: detail-doc
parent: BEP-1085 (v2 Go Code Structure)
scope: test kinds, per-layer fakes and helpers
depends-on: [layers.md, db-api.md]
-->

# BEP-1085: Tests and CI

## Design

### Test kinds and per-layer substitutes

![Test kinds and per-layer substitutes](tests.svg)

A DB test defaults to `dbtest`, which creates a DB from a template DB for each test, and there is no fake implementation that replaces the store. The PR gate and the separate integration job follow BEP-1083.

| Kind | Standard | Location | `go test -short` |
|---|---|---|---|
| unit | Pure logic with no external dependency | `_test.go` of the target package | Runs |
| Waiting for an external service | Waits for an external service or real time | `_test.go` of the target package | Skipped |
| `dbtest.New` | Behavior of a real PostgreSQL (query, constraint, transaction) | `_test.go` of the target package | Skipped |
| integration | Requests to an assembled or a running server. A separate job in CI | `tests/integration/` (`//go:build integration`) | Not built |

| Target | Rule |
|---|---|
| store | Verified on a real DB with `dbtest.New` |
| service | Tested with the real store of the same entity |
| reconcile | Tested with `runtime/fake`. The implementation runtime is not imported |
| Assembly | Verified by the smoke test of `app` and the integration tests |
