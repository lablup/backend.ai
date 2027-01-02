# tools/lint

`go tool lint` is golangci-lint with two module plugins: `bai`, the analyzers of `rules/`, and `devflow`, the shared analyzers of `github.com/lablup/devflow` (`go.mod` pins the commit).

`.golangci.yml` enables both, so only this command loads it. `go tool golangci-lint` is not a tool of the module, and plain `golangci-lint` fails with a plugin not found error.

| Command | Does |
|---|---|
| `go tool lint run` | Checks every code rule. CI (`lint`) runs it after `lint-config`; `devflow verify` on changed Go packages |
| `go tool lint fmt` | Formats. CI (`lint`, after `run`) and pre-commit run it |

## Layout

| Path | Content |
|---|---|
| `main.go` | Registers `bai` and `devflow` and runs the golangci-lint commands. A change of `docs/architecture/code/` changes the reported version, so the cache is not reused |
| `bai/` | The plugin: returns `rules.All()` |
| `rules/` | One file per analyzer, with its constructor and the data of the rule. A large exception list goes in `<name>_exceptions.go` |
| `rules/rules_test.go` | `analysistest` cases of the analyzers |
| `rules/golangci_test.go` | Compares the `devflow` settings of `.golangci.yml` with `rules/` and checks `anyuse.allow` |
| `lint_test.go` | Runs the real command with `.golangci.yml` on a fixture module: the rules set in `.golangci.yml` |

golangci-lint's cache does not see the code of `rules/`: after you change an analyzer, run `go tool lint cache clean`, or point `GOLANGCI_LINT_CACHE` at an empty directory. CI separates its cache by a file hash (`.github/AGENTS.md`).

## Shared rules

- CI (`lint`, `go tool devflow lint-config`) checks `.golangci.yml` and the golangci-lint version of `go.mod`.
- The rules it compares them with are in `docs/lint-rules.md` of devflow.
- A rule not followed goes in `lint.exceptions` of `.devflow.yaml` with its reason. An unneeded exception fails.
- When you move the devflow commit in `go.mod`, check its new rules: follow each one or add an exception.

## Add a code rule

1. Express it as a setting of an existing linter in `.golangci.yml`: `forbidigo` for a function or a type, `depguard` for an import, `gochecknoinits` for `init`.
   - Put the exception directories in `linters.exclusions.rules`, with a `text` condition so another rule's issues are not excluded.
   - Add the violation and the allowed case to `fixtureFiles` in `lint_test.go`.
2. When no linter expresses it, add an analyzer. A rule that is not specific to this repository goes to devflow, not to `rules/`:
   - Add it there by "Adding a rule" of `lint/README.md` of the devflow repository.
   - Here, move the pinned commit of `github.com/lablup/devflow` in `go.mod` and set the rule in `.golangci.yml`. It reports under the linter name `devflow`.
   - Add the violation and the allowed case to `fixtureFiles` in `lint_test.go`.
3. A rule of this repository alone goes to `rules/` and reports under the linter name `bai`:
   - Write `rules/<name>.go` with an exported constructor `func <Name>() *analysis.Analyzer`. A package-level variable is not allowed, so the analyzer is built in the function. Skip a generated file with `files(pass, ...)`.
   - Add the constructor to `All()` in `rules/rules.go`.
   - Test it in `rules/rules_test.go`: every violation and every allowed case of the rule with `testCase` (`want` lists the line and the message).
4. Run `go test ./tools/lint/...` and `go tool lint run`.

The `bai` plugin loads types, so a rule of `rules/` may read `pass.TypesInfo`.
