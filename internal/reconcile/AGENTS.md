# reconcile: Guardrails

The contract of the worker's reconcile layer is in `doc.go`; the background is in `KNOWLEDGE.md`. Until BAI-2200 changes `doc.go`, `KNOWLEDGE.md` describes the target structure and `doc.go` the previous contract. The layer and import rules are in `internal/AGENTS.md`.

## Attach an entity

In this order:

1. The transition table: `lifecycle.Transitions` for the deletion lifecycle, or a table the entity declares with `worker.Transition`.
2. The store of the Machine, `store/worker/<entity>`: the candidate query, the current state read and one operation per transition. An operation runs `lease.CheckTerm`, the row lock, the precondition, the effect and the record of the successful transition in one transaction, and returns a fact. It neither decides nor records a failure.
3. The Machine, `worker/machines/<entity>`: defines the store operations it needs as its own interface and provides `Candidates`, `Current` and `Steps`.
4. A Step, `worker/machines/<entity>/<step>.go` (package `<entity>machine`): one file per transition. It declares the transition and decides the result (`Done`, `Stale`, `Retry`) and the failure content from the fact of the store operation.
5. An `Action` when a state starts external work.
6. The registration with `reconcile.Register` in `worker/app`.

## Change the contract

- When you change the contract in `doc.go`, change the contract section of `KNOWLEDGE.ko.md` and `KNOWLEDGE.md` in the same change. `go run ./tools/doclint check --base origin/v2` (pre-push and CI) and `--staged` (pre-commit) fail when a source of a `KNOWLEDGE.md` changes without it.
