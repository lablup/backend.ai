# reconcile: Guardrails

The contract of the worker's reconcile layer is in `doc.go`; the background is in `KNOWLEDGE.md`. The layer and import rules are in `internal/AGENTS.md`.

## Attach an entity

In this order:

1. The transition table: `lifecycle.Transitions` for the deletion lifecycle, or a table the entity declares with `worker.Transition`.
2. The `Machine` in `store/postgres/reconcile/<entity>`: `Candidates`, `Current` and `Apply`, which runs one transition in one transaction.
3. An `Action` when a state starts external work.
4. The registration in `worker/app`.

## Change the contract

- When you change the contract in `doc.go`, change the contract section of `KNOWLEDGE.ko.md` and `KNOWLEDGE.md` in the same change. `go run ./tools/doclint check --base origin/v2` (pre-push and CI) and `--staged` (pre-commit) fail when a source of a `KNOWLEDGE.md` changes without it.
