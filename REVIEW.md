# PR review criteria

A PR review follows this document. The review reads the `AGENTS.md` of the base branch of the PR (`v2`). A finding names the section of the `AGENTS.md` it rests on.

## What to raise

A change that breaks a structure criterion is Must fix. The rule is in the section it points to and is not repeated here.

| Criterion | Basis |
|---|---|
| Layer responsibility: code with no import that does the work of another layer (permission decision, SQL, business rule) | `internal/AGENTS.md`, "Layers" table, Does not column |
| A change that widens a `depguard` rule or an exception in `.golangci.yml` to let an import pass | `internal/AGENTS.md`, "Assembly", last item |
| Assembly: a setting read outside `Options`, an object built inside a method, a DI library, a global service | `internal/AGENTS.md`, "Assembly", the `Options` and Construction items |
| Store pattern: the one transaction order (permission decision, read and write, permission graph, history, audit) is not followed | `internal/store/postgres/service/AGENTS.md`, table |
| Store pattern: query name and method | `internal/store/postgres/AGENTS.md`, "Query rules" |
| Store pattern: search frame (`Spec`, `Cond`, scope, page, order) | `internal/store/postgres/search/AGENTS.md` |
| Store pattern: choice of the `Gate` method of the permission decision | `internal/store/postgres/rbac/AGENTS.md` |
| Store pattern: audit record | `internal/store/postgres/audit/AGENTS.md` |
| Store pattern: permission graph `Writer` | `internal/store/postgres/graph/AGENTS.md` |
| Store pattern: desired state history | `internal/store/postgres/history/AGENTS.md` |
| An implementation that differs from the precedent of an entity of the same kind | `service/<entity>` and `domain/<entity>` of that entity. A finding names the precedent path |

## What not to raise

Do not raise again what the checks below catch.

| Check | Catches |
|---|---|
| golangci-lint of `go tool lint run` | `depguard` (the layer imports, and the `database/sql` import of the `domain` rule), `forbidigo`, `exhaustive`, `revive`, `gochecknoinits`, `bodyclose`, `rowserrcheck`, `nolintlint` |
| `bai` analyzers of `go tool lint run` | `blankimport`, `packagevar`, `deferrelease`, `goroutine`, `resultcount`, `nameconversion`, `anyuse`, `siblingimport` |
| `ci-gate` | Every required check (`.github/AGENTS.md`) |
| `go test -short` | Tests with no external dependency |
| sqlc vet | Query validity and the `Seq Scan` check |

## Files not to read

Do not read a generated file. The list is `linguist-generated` in `.gitattributes` and the generated packages in `internal/AGENTS.md`.

- `internal/api/**/gen/**`
- `internal/store/postgres/**/sqlgen/**`
- `internal/store/postgres/schema/tables.go`
- `api/schema.graphql`
- `api/openapi.yaml`

Check why a generated file changed in its source (`queries.sql`, `migrations/*.sql`, `sqlc.yaml`, the API definition).

## Severity

The criteria for Must fix, Should fix and Follow-up are the "Severity" table of `.claude/skills/local-review/SKILL.md`.
