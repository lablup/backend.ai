---
name: v2-released-frontend-job-decisions
type: decision-table
description: "Periodic job of the worker that removes releasing ingress frontends and the Services of ended replica groups and sessions, with its limits"
scope: internal/worker/periodic/releasedfrontend
keywords: [released_ingress_frontend, ingress frontend, Service, runtime_objects, periodic job]
sources:
  - internal/worker/periodic/releasedfrontend
  - internal/store/worker/releasedfrontend
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-02
status: stable
---

# Releasing ingress frontend job

The worker job removes what an ingress leaves behind after its frontend, session or deployment ends.

## A periodic job of the worker removes the releasing ingress frontends

| Decision | Where it is fixed |
|---|---|
| Every 15 seconds the job of the lease `released_ingress_frontend` deletes the routes and then the row of each frontend that has been releasing for 1 minute. In that minute a call that writes a route from what was read before the release ends (limit 10 seconds). The type and the state of the target are not read | `internal/worker/periodic/releasedfrontend/job.go` |
| The claim rows of the name and port go with the frontend, after its routes are deleted. A backend left with no frontend is deleted with its ingress only when the deletion of the ingress is wanted (`desired_state` is `purged`) or its target has ended, and then the other frontends of that deployment become pending. Otherwise the backend, the ingress and its tokens stay, and a frontend added again to the same app uses them. | `internal/store/common/ingressclaim/change.go` |
| With no execution environment and no default one in the worker there is no route | `AppAddressRouter.DeleteRoute` in `internal/worker/environment/router.go` |
| A change or clear of the execution environment set on a resource group whose sessions or deployments have an ingress frontend, and a change of the namespace of an environment with such a group, is a conflict (releasing ones included). A group with no environment takes its first one with them: they have no route in a cluster, as a group is not cleared while one is left and a worker with no default environment writes none for it. The write of the first one makes them pending. A write that creates a frontend locks the row of the resource group of its target `FOR SHARE`. A change of the API address or the credential of an environment is not rejected, so pointing it at another cluster leaves the routes of the previous one. When a cluster is gone and frontends remain, both the change of the environment of the group and of the namespace are conflicts. Pointing `api_address` and `credential_id` at a reachable cluster lets the deletion of the absent routes succeed, so the releasing frontends are removed. When `ca_bundle` is set, change it to that of the new cluster too or clear it. Purge a frontend that is not releasing, or end its session, first | `internal/store/common/groupcluster` |
| A frontend whose routes could not be deleted stays and is tried again in the next pass. While its execution environment cannot be reached or is not registered, the frontend, its name and its port stay. After a request that timed out, the other frontends of that environment wait for the next pass. Until then the purge of the deployment is a conflict | `internal/worker/periodic/releasedfrontend/job.go` |
| The same job deletes the Service of each terminating or terminated replica group, 1 minute after it took that state and once every frontend of the deployment is `applied` (a deployment to be terminated has to have none). A terminating group is never used again. The result is recorded in `runtime_objects` (kind `app_service`); a failure is tried again, and the deletion of an absent Service is success | `internal/store/worker/releasedfrontend` |
| The same job deletes the Service of each finished session, 1 minute after its end and once no ingress frontend of it is left. It then deletes the registration in `runtime_objects` (kind `session_app_service`), after which the retention purges the session. A failure is recorded on the registration and tried again in a later pass, behind the ones not tried. A finished session never runs again and gets no frontend | `internal/store/worker/releasedfrontend` |
| Before the purge of a deployment deletes the group rows, it keeps in `runtime_objects` the execution environment of each Service not recorded as deleted. The job deletes that row once it has deleted the Service | `KeepGroupServices` (`internal/store/api/deployment/queries.sql`) |
| Limit: the Services of a deployment purged before this record existed stay. When the execution environment of the resource group changes after a group ended and before its Service is deleted, the Service stays in the previous cluster. The same holds for the Service of a session when it changes after the last frontend of the session went and before the Service is deleted | `internal/store/worker/releasedfrontend` |
| Limit of a late write: an address write read before the group ended that reaches the cluster after the Service is deleted makes the Service again, and it stays. The same holds for a write started before a session ended | `internal/worker/appwrite/write.go` |
| The record of a purged group whose execution environment is deleted is dropped without asking a cluster, so the Services of that cluster stay. A registered environment that cannot be reached is tried again | `internal/store/worker/releasedfrontend` |
