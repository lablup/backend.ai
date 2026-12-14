---
name: sokovan-deployment-rollback
type: design-rationale
description: deployment rollout rollback under the sokovan deployment coordinator - why a rolled-back initial deploy is kept while replicas serve and destroyed when none does, why the desired replica count stays, what the deployment history records of the decision
scope: src/ai/backend/manager/sokovan/deployment
keywords: [rollback, initial deploy, DeployingRollingBackHandler, serving replica, check_serving_replicas, for_ended_rollout, search_serving_views, DESTROYING]
sources:
  - src/ai/backend/manager/sokovan/deployment/handlers/deploying_rolling_back.py
  - src/ai/backend/manager/sokovan/deployment/group/scaling/handlers/reconcile.py
  - src/ai/backend/manager/sokovan/deployment/route/handlers/warming_up.py
generated:
  by: claude-code/fable-5
  at: 2026-12-14
status: draft
---

# Sokovan deployment: Knowledge

> Rules: `../AGENTS.md`. Architecture: `README.md`. The sokovan coordinator model the handlers
> run under: [`../KNOWLEDGE.md`](../KNOWLEDGE.md).

Korean: [KNOWLEDGE.ko.md](KNOWLEDGE.ko.md)

This package holds the deployment side of the sokovan coordinator: the handlers and the
reconcilers that advance a deployment and its replicas in ticks. This document covers what a
rollback does with an initial deploy.

## A rolled-back initial deploy is kept while replicas of it serve

- Rolling back restores the current revision, and an initial deploy has none to restore.
- With no replica serving it goes to DESTROYING, because it would otherwise stay a READY
  deployment that serves nothing.
- With at least one replica of the deploying revision serving it ends the rollout on that
  revision and goes READY, because destroying it would terminate replicas that take traffic.
- The desired replica count stays as requested, so a replica still coming up counts toward it
  and the scaling reconcile replaces it only after its session ends.

## A replica is serving once its first health probe passes

- A route turns RUNNING with traffic ACTIVE only when the warming-up probe succeeds.
- The rollback counts with the query the scaling reconcile counts with, so both mean the same
  replicas by serving.

## The history carries the count either way

- Every initial deploy that reaches the rollback records the step `check_serving_replicas` with
  "N of M replicas serving", whether it is kept or destroyed.
- A destroyed one also carries the message "Initial deployment has no serving replica".
