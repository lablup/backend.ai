# internal/manager: Guardrails

> Layer figures: [assembly](../../docs/architecture/code/assembly.svg). Assembly rules: "Assembly" of `internal/AGENTS.md`.

| Package | Does | Does not | Defines |
|---|---|---|---|
| `manager/app` | listen | decide an operation | none |

- `manager/app/routes.go` registers the REST tags and the GraphQL endpoint under `/api`.
