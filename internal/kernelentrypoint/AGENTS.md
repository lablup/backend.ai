# internal/kernelentrypoint: Guardrails

> Layer figures: [assembly](../../docs/architecture/code/assembly.svg).

| Package | Does | Does not | Defines |
|---|---|---|---|
| `kernelentrypoint/app`, contract in `domain/kernelentrypoint` | the resident process of a kernel container (`kernelentrypoint/app/doc.go`) | import anything of the module but the contract and `routine` | `Config`, the variables, the result and the exit codes |
