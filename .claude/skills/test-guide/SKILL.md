---
name: test-guide
description: Guide for writing Go tests. Agree the scenarios first, then follow the criteria for choosing between a unit test, -short, dbtest.New and an integration test, how to write them and the commands to run them. Use when writing or running tests.
tags:
  - testing
  - test-scenarios
---

> Steps 3 and 4 of the workflow (the "Workflow" table in AGENTS.md).

# Test guide

Agree the scenarios first, then report the verification status of each scenario as you implement. The center is the scenario list and its verification status. Writing the test first (TDD) is optional.

## 1. Propose the scenarios first

Before writing code or tests, draft the scenarios and get the user's input.

1. Draft the success, error and boundary scenarios from the requirement.
2. Show them to the user and take the missing cases and the expected results.
3. Fix the merged list. This list is the criterion for "done".

```markdown
## Test target: <feature>

### Success
1. <primary case> → <expected result>

### Error
1. <invalid input> → <returned error>
2. <missing target> → <returned error>

### Boundary
1. <empty value, zero, maximum, last page> → <expected result>
```

The axes that derive scenarios:

| Axis | Question | Example |
|---|---|---|
| Primary path | What is the primary success? | Valid input → created |
| Variation | Is there another valid input or state? | Optional field omitted → default applied |
| Missing | Is a referenced target missing? | Unknown id → `ErrNotFound` |
| Validation | Is there an invalid input? | Negative quantity → validation error |
| Conflict, state | Is it a duplicate, or does the current state not fit? | Create with an existing name → conflict error |
| Boundary | Is there an empty value, zero or a maximum? | Offset past the total count → empty list |
| Idempotency, concurrency | Is the call repeated or parallel? | Run again → no duplicate effect |

Take the error scenarios from the errors the code returns (the values told apart with `errors.Is` and `errors.As`). Give every scenario a concrete expected result or error. "Should fail" is not a criterion.

## 2. Report the verification status per scenario

| Scenario | Test | Status |
|---|---|---|
| Returns the record when present | `TestGet_Found` | pass |
| Returns `ErrNotFound` when missing | `TestGet_NotFound` | pass |
| Offset past the end | none | not covered yet |

- Do not hide a missing scenario (`not covered yet`).
- When the user adds a scenario during the work, add it to the list and the table.
- A scenario is done only when its test exists and passes.

## 3. Choose the kind of test

| Kind | Criterion | Location | `go test -short` |
|---|---|---|---|
| Unit test | No external dependency. Pure logic, conversion, validation | `_test.go` in the target package | Runs |
| Test skipped by `-short` | Waits for an external service or real time | `_test.go` in the target package | Skipped |
| `dbtest.New` test | Checks the behavior of a real PostgreSQL: queries, constraints, transactions | `_test.go` in the target package | Skipped |
| Integration test | Sends requests to a running server | `tests/integration/` | Not built |

- A unit test does not mock the database. Check the database behavior with `dbtest.New`.
- Do not wait with `time.Sleep` under `-short`.
- Skip a test that waits for an external service or time under `-short`, as `dbtest.New` does.

## 4. Write

One scenario is one test: prepare, run, check. Write several inputs table-driven.

### Unit test

```go
func TestNormalizeName(t *testing.T) {
	const in, want = "  Default ", "default"
	if got := example.NormalizeName(in); got != want {
		t.Errorf("NormalizeName(%q) = %q, want %q", in, got, want)
	}
}
```

### Test skipped by `-short`

```go
func TestSlowThing(t *testing.T) {
	if testing.Short() {
		t.Skip("skipped by -short")
	}
	// ...
}
```

### `dbtest.New`

`dbtest.New(t)` returns the `*pgxpool.Pool` of a new PostgreSQL database with the schema of the migrations and the rows of `internal/dbtest/seed/minimum`.
The other rows the migrations insert are not there.

- It skips the test under `-short` or without `TEST_DATABASE_URL`. It fails when `CI` is set and `TEST_DATABASE_URL` is missing.
- When the test ends, it closes the pool and deletes the database. It can be called from a `t.Parallel` test.
- After you add a test that calls `dbtest.New` or `dbtest.ReadOnly`, or change SQL, a table constant or a migration, run `go generate ./tools/dbuses` and commit the `uses_gen_test.go` files. A package with its own `TestMain` calls `useTables()` in it before `m.Run()`.
- A test that passes fails on cleanup when it accessed a table its package does not register. Left out are tables the test made and, unless the SQL of the test names them, tables a foreign key links to a registered one. A test that traces such a pool adds its tracer with `dbtest.Trace`.

```go
func TestCountDomains(t *testing.T) {
	pool := dbtest.New(t)

	got, err := example.CountDomains(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	if want := 0; got != want {
		t.Errorf("CountDomains() = %d, want %d", got, want)
	}
}
```

### Integration test

- Put it in `tests/integration/` and add `//go:build integration` at the top of every Go file. `ci-gate` rejects a file without the tag.
- The test file is `package integration`. A test against a running server gets its address with `Endpoint(t)` and skips without `INTEGRATION_ENDPOINT`.
- A test that runs several servers together (the manager and the worker) starts them in the test with their `app` packages on `migrationtest.New` and skips without `TEST_DATABASE_URL`. It is here because an `app` package does not import another, tests included.
- CI does not run it.

```go
//go:build integration

package integration

func TestSomething(t *testing.T) {
	endpoint := Endpoint(t)
	// send requests to endpoint
}
```

### API scenario test

An API scenario runs one WebUI scenario against a running server through the API and records the APIs it called. `tests/integration/deployment_scale_test.go` is the example.

- `RunScenario(t, <name>, <protocol>, <body>)` takes the name of the WebUI scenario (`deployment.scale`) and `ProtocolGraphQL` or `ProtocolREST`. The body is `func(t, s)`, and one scenario run is one (sub)test.
- `s.Call(<phase>).GraphQL` and `.REST` make the calls: `PhaseSetup` prepares resources, `PhaseScenario` is what the scenario checks, `PhaseCleanup` removes them.
- `s.CallAsUser(t, <phase>)` makes the calls as a plain user, and skips the test without `INTEGRATION_USER_TOKEN`.
- `s.Address(t, AddressSetA)` or `AddressSetB` calls the HTTPS address of a session or a deployment with `Get(ctx, <subdomain>, <path>, <header>)` and gives `Domain()`; it skips the test without a variable of the set. Its requests are not in the scenario line.
- Name a resource with `s.Name`, remove it with `Cleanup`, and wait with `Wait`. Register the cleanup before the create request, and find the resource by name (`IDsByName`) when no id came back.
- Register a password with `s.Secret` before it is sent, and a new token of a response right after it is received.
- A failed call returns a `*CallError` (`Status`, `Codes`). A scenario that expects a rejection, and a cleanup that meets a 404, check it with `errors.AsType[*CallError]`.
- Pick the project, the image and the resource group by name (`ProjectID`, `ImageID`, `ResourceGroupID`), never the first item of a list.

| Variable | Value |
|---|---|
| `INTEGRATION_ENDPOINT` | Server address without `/api`. Unset skips the test |
| `INTEGRATION_TOKEN` | Token of a superadmin. Unset with an endpoint fails the test |
| `INTEGRATION_USER_TOKEN` | Token of a plain user (`BAI_LOCAL_VIEWER_TOKEN` of `env` on the local stack). Unset skips the tests that use it |
| `INTEGRATION_ADDRESS_CA` | Path of the PEM file of the CA of the addresses. Unset skips the tests that call an address |
| `INTEGRATION_ADDRESS_A_DOMAIN`, `INTEGRATION_ADDRESS_A_PORT` | Wildcard domain of a set of public addresses, and the port on `127.0.0.1` that reaches it. Unset skips the tests that use the set |
| `INTEGRATION_ADDRESS_B_DOMAIN`, `INTEGRATION_ADDRESS_B_PORT` | The same of another set |
| `INTEGRATION_ADDRESS_AUTH_DOMAIN`, `INTEGRATION_ADDRESS_AUTH_PORT` | The same of a set of addresses of an authenticated ingress gateway group |
| `INTEGRATION_PROJECT`, `INTEGRATION_RESOURCE_GROUP` | Names, default `default` |
| `INTEGRATION_IMAGE` | Image name, default `bai-local-kernel-bai-local:1` (`<cluster>` in `bai-local-kernel-<cluster>:1`) |

On the local stack (`scripts/k8s-local-stack.sh up`) the address is that of `env` without `/api/v2`, and the token is `BAI_LOCAL_TOKEN`.
Each `BAI_LOCAL_ADDRESS_<name>` of `env` (`CA`, `A_DOMAIN`, `A_PORT`, `B_DOMAIN`, `B_PORT`, `AUTH_DOMAIN`, `AUTH_PORT`) is the value of `INTEGRATION_ADDRESS_<name>`.

#### Scenario line

Readers outside this repository parse this format. Do not change it.

Each scenario run writes one line to standard output when it ends, passed or failed: the marker `BAI-SCENARIO `, then one JSON object.

```
BAI-SCENARIO {"scenario":"deployment.scale","protocol":"graphql","test":"TestDeploymentScale/graphql","result":"pass","calls":[{"phase":"scenario","api":"updateDeployment","status":200}]}
```

| Key | Value |
|---|---|
| `scenario` | Name of the WebUI scenario |
| `protocol` | `graphql` or `rest`: how the `scenario` calls are made. Setup and cleanup calls may use the other |
| `test` | Test name (`t.Name()`). It joins the line to the test in a parallel run |
| `result` | `pass`, `fail` or `skip` of the test, cleanup included |
| `calls` | The calls in order. Equal calls in a row (same phase, API, status and error codes) are one item. The number of items is not the number of calls |
| `calls[].phase` | `setup`, `scenario` or `cleanup` |
| `calls[].api` | GraphQL: the root field (`updateDeployment`). REST: the method and the path template of `api/openapi` (`PATCH /v2/deployments/{deployment_id}`) |
| `calls[].status` | HTTP status, `0` when no response came |
| `calls[].errors` | Error codes, absent without one. GraphQL: `errors[].extensions.code` (`unknown` without it), also with status 200. REST, and a GraphQL request rejected before it runs (such as 401): `error_code` of the response |

- A call succeeded when `status` is 2xx and it has no `errors`. A call without a response (`0`) and an error response that is not JSON failed, but have no `errors`.
- The result is `fail` when the body or a subtest panics.
- A test skipped for a missing endpoint and a test process that is killed (`-timeout`, a panic in a goroutine the test started with `go`) write no line. When a panic ends the process, the scenarios left write no line either.
- The line starts at column 0 and has no file and line prefix.
- `go test -json` splits a long line into several `output` events. Join the `Output` of the events before splitting into lines.

```
go test -tags integration -count=1 -timeout 4h -json ./tests/integration/... | jq -j 'select(.Action=="output").Output' | grep '^BAI-SCENARIO '
```

- With parallel tests the `Test` of the event may name another test. Use the `test` of the line.

### Database tests of an entity

The database tests of an entity store (`store/api/<entity>`) hold:

1. One basic flow.
2. One permission refusal.
3. The rules of the entity.

A case of a shared behavior goes in the test of `search`, `pipeline` or `standard`, not in the entity test. The tests of those three packages hold no case of one entity (depguard: they import no entity package).

| Shared behavior | Left in the entity test |
|---|---|
| Filter operators, `And`, `Or`, `Not`, empty lists, two sort keys, page cases, over the maximum, negative values (`search`) | `searchtest.CheckFilterColumns`, and one check each that sort, page and skip are passed on |
| Refusal and no actor of a write, one item or bulk (`standard`, `pipeline`) | The DB-free operation test below. Without it, add it first |
| Rollback when the audit write fails (`pipeline`) | Nothing |
| Number of wakeups of a purge (`standard`) | One check that the wakeup names the entity type |

Keep a database test for each of these that the entity has:

- The permission refusal of each read (`Get`, `BulkGet`, `GlobalSearch`, `GlobalAggregate`): a read writes no audit row.
- The permission refusal of each operation that calls `pipeline` and not `standard`.
- A list read with `pipeline.ReadNested`: permission refusal, no actor, a repeated parent, an unreadable row left out.
- One test per operation that fails when the store runs another operation in its place.
- Concurrent requests, row locks and the read target.
- A relation filter: `CheckFilterColumns` compares one mode of it.
- A case the shared tests do not have, such as a bulk write that goes on after an item aborted its savepoint with an SQL error.
- An empty list of each bulk operation. The maximum and a repeated id go in the DB-free test of `ValidateBulkIDs` in `internal/domain/<entity>`.

A value the entity converts or picks before it calls the shared code gets one check, because the shared tests see only the converted value:

- The time zone of an aggregate (an unknown one).
- A nil list and an empty list that mean different things (an empty aggregate order).
- The `Entity` of a `search.Spec`: one case per Spec that expects the error code `<entity>_search_bad-request`.
- The row → domain conversion of each field, a NULL column included.

Check how the entity is connected to the shared code:

| Connection | Check |
|---|---|
| Filter columns | `searchtest.CheckFilterColumns` under `-short`, on the Spec the store uses, not a copy built with the same values |
| Hand-written enum filter | A DB-free test that compares the `Cond` of each operator and of an empty value (`TestEnumFilterConditions` of `store/api/domain`) |
| Sort index | `searchtest.CheckOrderIndexes` on `dbtest.ReadOnly` |
| Operation declarations | A DB-free test that compares the entity type, permission, action name and code operation of each operation (`TestOperations` of `internal/domain/domain`) |
| Standard operation calls `standard` | The lint `standardop` (`go tool lint run`) |

Test data and database:

- Make domains, users, projects, resource policies and roles with `internal/dbtest/seed` (`seed.NewDomain`, `seed.NewUser`, `seed.NewProject`).
- Take test data that several entities need from `internal/dbtest/seed`.
- A test of a shared store takes a domain rule or a read of another layer it checks against from `internal/dbtest/ruletest`.
- Use `dbtest.ReadOnly` for a test that writes nothing, such as a check of query plans. Its database is shared by all tests.
- A test that runs `ANALYZE`, `VACUUM` or `REINDEX` uses `dbtest.New`: a read-only transaction does not stop them.
- A test outside `internal/store` that runs the product on an installed database uses `migrationtest.New`, which applies all the files.
- A test of the migrations uses `internal/dbtest/migrationtest`: `NewFrom` for a set of migration files, `NewSeeded` to add rows between two sets.
- A test of a migration that needs the server or an entity store is in that package.

## 5. Run

Run only the tests you changed or added.

| Do | Command |
|---|---|
| All unit tests | `go test -short ./...` |
| One package, one test | `go test -short -run <test name> ./<package>/` |
| With the database | `TEST_DATABASE_URL=<postgres URL> go test -race ./<package>/` |
| Integration | `INTEGRATION_ENDPOINT=<server address> INTEGRATION_TOKEN=<token> TEST_DATABASE_URL=<postgres URL> go test -tags integration -count=1 -timeout 4h -v ./tests/integration/...` |
| API scenarios | `INTEGRATION_ENDPOINT=<server address> INTEGRATION_TOKEN=<token> go test -tags integration -count=1 -timeout 4h -v ./tests/integration/...` |

- Start the local database with `/halfstack` and use the `TEST_DATABASE_URL` written there.
- The PR checks of CI are `docs-only`, lint, build, `test-short`, `test-db`, the generated code diff and `sql-check` (the SQL test against PostgreSQL 16).
- `test-short` runs `go test -short`.
  - A push to `v2` runs every package.
  - A pull request runs the packages with a changed file and the tests of `tools/prtests/inputs.go`, without `internal/store/common/sql` (`.github/AGENTS.md`).
- When you write a test that compares a list or a constant of another package, add it to `comparingTests` in `tools/prtests/inputs.go`, or a pull request that changes only that package skips it.
  - A test that reads a file outside its package goes in `comparingTests` or `pathInputs`; `TestEveryOutsideReadIsListed` fails without it.
- `test-db` runs `go test` with PostgreSQL 16, without `-short` and `-race`. A database test that fails blocks the pull request.
  - A push to `v2` runs every package except `internal/store/common/sql` (which `sql-check` runs).
  - A pull request runs the packages with a changed file, and of `internal/worker/app`, `internal/manager/app` and `tools/v1db` the tests their changed test files ask for.
  - It runs the tests of `internal/store/common/migrate` that its migrations and changed test files need (`.github/AGENTS.md`).
- Name the test of a migration `TestMigration<number>...`: a pull request that adds a migration fails without one.
- A pull request that changes only files other than Go under `proposals/` and `changes/unreleased/` skips `test-db` (`.github/AGENTS.md`).
- The `-race` run (`go test -race ./...` with PostgreSQL 16) runs in `v2-full-check` every 3 hours on the newest commit of `v2` and on a release; it does not run on a pull request or a push.
- Fix a warning and an error; do not suppress or skip it. Do not use `//nolint` except for a false report of a linter (root `AGENTS.md`).

## Related documents

- `/halfstack`: the PostgreSQL for local database tests
- `/submit`: the commit and the PR after the tests
- `internal/dbtest/dbtest.go`: the behavior of `dbtest.New`

Next: `/writing`
