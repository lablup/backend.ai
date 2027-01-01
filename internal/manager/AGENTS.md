# internal/manager: Guardrails

> Layer figures: [assembly](../../docs/architecture/code/assembly.svg). Assembly rules: "Assembly" of `internal/AGENTS.md`.

| Package | Does | Does not | Defines |
|---|---|---|---|
| `manager/app` | creates implementations, passes them into ports, and starts and stops the server (listener, `http.Server`, mounting the entry handlers) | decide an operation | none |
| `manager/roleseed` | reads the role preset seed files, for the seed command and `tools/figure` | import anything of the module but `domain` | none |

- `manager/app/routes.go` registers the REST tags and the GraphQL endpoint under `/api`.
