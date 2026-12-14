---
name: sokovan-coordinator-model
type: design-rationale
description: tick-based coordinator operating model (schedule, deployment, replica, idle check), handler vs coordinator responsibility split, replica-over-route terminology, declarative status_transitions rationale, reconcile/stages direction
scope: src/ai/backend/manager/sokovan
keywords: [coordinator, handler, tick, status_transitions, retry, reconcile]
generated:
  by: claude-code/fable-5
  at: 2026-08-10
updated:
  by: claude-code/fable-5
  at: 2026-12-14
status: stable
---
# Manager Sokovan layer: Knowledge

> For the rules, see `AGENTS.md` in the same directory. For detailed architecture, see `README.md` (and `scheduler/README.md`,
> `deployment/README.md`); for the design, see `proposals/BEP-1030` (status transitions) and `BEP-1033/*`.

Korean: [KNOWLEDGE.ko.md](KNOWLEDGE.ko.md)

## Operating model (tick-based coordinator)

The coordinators (Schedule / Deployment / Replica) run one tick periodically, querying entities in the target status and
passing them to the handlers. The idle checker (`idle_check/`) also lives in sokovan and follows the same tick model.

Terminology: prefer **replica** over "route" in new code and docs: the `route` naming
(e.g. `deployment/route/`) is the outgoing form of the same concept.

- **handler**: judges and returns only the result of its action (success / failure / skip, etc.).
- **coordinator**: takes on history-based judgment such as retry / timeout / give_up and applying status transitions, centrally.

Rationale for the guardrails:
- Why each handler is its own module: even as lifecycle stages grow, "one file = one stage" keeps them isolated and easy to trace.
- Why `status_transitions()` is declarative: the target status per result must be visible in the code so the coordinator can
  apply transitions consistently and leave an audit trail.
- Why responsibility is split: history-based retry/timeout/give_up is not duplicated across handlers; the coordinator handles it centrally.

## A rolled-back initial deploy is kept while replicas of it serve

- A rollout that cannot finish goes to DEPLOYING / ROLLING_BACK, and rolling back means
  restoring the current revision. An initial deploy has no current revision to restore.
- With no replica serving, the deployment goes to DESTROYING: left as it is, it would be a READY
  deployment that serves nothing.
- With at least one replica of the target revision serving, the rollout ends on that revision and
  the deployment goes READY. Destroying it would terminate replicas that take traffic.
- The desired replica count stays as requested. A replica still coming up counts toward it, so
  the scaling reconcile replaces it only after its session ends.

## Forward direction

- The scheduler will be fully integrated into a reconcile/stages structure (for details, see the manager top-level `AGENTS.md`).
