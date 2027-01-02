# tools/lint

`go tool lint` is golangci-lint with two module plugins: `bai`, the analyzers of `rules/`, and `devflow`, the shared analyzers of `github.com/lablup/devflow` (`go.mod` pins the commit).

`.golangci.yml` enables both, so only this command loads it. `go tool golangci-lint` is not a tool of the module, and plain `golangci-lint` fails with a plugin not found error.

| Command | Does |
|---|---|
| `go tool lint run` | Checks every code rule. CI (`lint`) runs it first; `devflow verify` runs it on the packages of the changed Go files |
| `go tool lint fmt` | Formats. CI (`lint`, after `run`) and pre-commit run it |

## Layout

| Path | Content |
|---|---|
| `main.go` | Registers `bai` and `devflow` and runs the golangci-lint commands. A change of `docs/architecture/code/` changes the reported version, so the cache is not reused |
| `bai/` | The plugin: returns `rules.All()` |
| `rules/` | One file per analyzer, with its constructor and the data of the rule. A large exception list goes in `<name>_exceptions.go` |
| `rules/rules_test.go` | `analysistest` cases of the analyzers |
| `lint_test.go` | Runs the real command with `.golangci.yml` on a fixture module: the rules set in `.golangci.yml` |

golangci-lint's cache does not see the code of `rules/`: after you change an analyzer, run `go tool lint cache clean`, or point `GOLANGCI_LINT_CACHE` at an empty directory. CI separates its cache by a file hash (`.github/AGENTS.md`).

## Add a code rule

1. Express it as a setting of an existing linter in `.golangci.yml`: `forbidigo` for a function or a type, `depguard` for an import, `gochecknoinits` for `init`.
   - Put the exception directories in `linters.exclusions.rules`, with a `text` condition so another rule's issues are not excluded.
   - Add the violation and the allowed case to `fixtureFiles` in `lint_test.go`.
2. When no linter expresses it, add an analyzer. Add a rule that is not specific to this repository to devflow, not to `rules/`:
   - Write `rules/<name>.go` with an exported constructor `func <Name>() *analysis.Analyzer`. A package-level variable is not allowed, so the analyzer is built in the function. Skip a generated file with `files(pass, ...)`.
   - Add the constructor to `All()` in `rules/rules.go`.
   - Test it in `rules/rules_test.go`: every violation and every allowed case of the rule with `testCase` (`want` lists the line and the message).
3. Run `go test ./tools/lint/...` and `go tool lint run`.

An analyzer reports under the linter name `bai`. The plugin loads types, so a rule may read `pass.TypesInfo`.
