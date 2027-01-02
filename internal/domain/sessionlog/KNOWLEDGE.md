---
name: v2-session-log-decisions
type: decision-table
description: "Decisions of the session log query: the cursor, the store position, the session scope defaults, the replicas"
scope: internal/domain/sessionlog
keywords: [session log, cursor, log data source, LogSource, logquery, replica]
sources:
  - internal/domain/logquery
  - internal/service/logquery
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-02
status: stable
---

# Session log query decisions

The design of the query is in [BEP-1103](../../../proposals/BEP-1103-v2-logs.md). These are the decisions of its contract.

| Decision | Where it is fixed |
|---|---|
| A cursor holds the position of each data source and a hash of the scope, time range, kernels, replicas, stream, contained text and order. The number of lines is not part of it, so it may change between pages | `internal/domain/sessionlog/cursor.go` |
| A cursor also holds the upper time bound of the query, chosen at the first page of a newest first query and not part of the hash. An oldest first query takes none, to read on a running session | `internal/domain/sessionlog/cursor.go` |
| A user, project or domain scope also decides the READ of deployments, apart from the sessions and with or without a deployment left. The lines of a replica without a session are read by `backendai_sessionless_deployment_id`, and their `sessionId` and `kernelId` are null | `internal/domain/sessionlog/sessionlog.go`, `internal/store/api/logquery` |
| The global scope takes the condition that the project id label is not empty, so the logs of nodes in the same store are not read and those of replicas without a session are. A `Condition` with no value and no `Present` is rejected before a plugin | `internal/domain/sessionlog/sessionlog.go`, `internal/datasourceplugin/logs.go` |
| A cursor is not signed. The hash keeps it from being read with other conditions by mistake and grants nothing: the scope conditions come from the permission decision of each request, and the query service takes the earliest of the upper bound, the Until of the input and the limit of the ingest delay. A plugin checks its position as input of a client | `internal/domain/sessionlog/cursor.go`, `internal/domain/logquery/query.go` |
| The defaults of a session scope (main kernels, creation and end of the session) come with the decision, which reads them in its transaction, so the service does not read the database for them again. The default start is the creation, not `started_at`: output comes before every kernel is running, and a restart writes `started_at` again. A session with no main kernel gets an empty result when the input names no kernel, as no kernel condition would read every kernel | `internal/domain/sessionlog/sessionlog.go` |
| The lines of the data sources are merged one by one. Lines of one time go by data source id, and newest first reverses it. A line with no time comes first in both orders. The order within a store is that of the store. The page ends when every line of a store that said it has more is taken | `internal/service/logquery/merge.go` |
| The data sources are queried one after another under one time limit. One that fails or cannot be used fails the query with no partial result | `internal/service/logquery/sessions.go` |
| A session query with no end time in the input reads to the end of the session plus `EndGrace`, for the lines written while it stops. The limit of the ingest delay always holds | `internal/service/logquery/sessions.go` |
| A session query whose kernels have a stored output (`kernels.container_log`, sessions migrated from v1) is answered from it alone. The output is read in the transaction of the decision. Lines are split on newlines, kernels go by creation time, rank in the session and id, and the cursor holds a kernel and a line number. The `\r` at the end of a line is dropped. Stored outputs of two or more kernels over `MaxStoredBytes` are rejected before they are read | `internal/store/api/logquery`, `internal/service/logquery/stored.go` |
| The decision returns every registered log data source: the data source of a node at the time a session ran is not stored | `internal/store/api/logquery` |
| The contained text matches anywhere in the body of a line, inside a word too, and case-sensitive. Word matching would not find `rro` in `error` | `internal/domain/logquery/query.go` |
| `logquery` makes the ids of a line from their text and the errors of a position, so a plugin imports no `domain/entity` | `internal/domain/logquery/plugin.go` |
| A position of a well-formed address that `query_urls` no longer holds is `InstanceChanged` (409), as the instance that answers changed; a malformed position is invalid input (400) | `internal/datasourceplugin/victorialogs/position.go` |
| A query that names replicas adds one more condition, so it only narrows what the permission allows: the session ids of the replicas that run as a session or the `backendai_runtime_id` of those that run without one. A replica that is not recorded adds nothing. With nothing at all the condition meets no line and the query goes on, so it answers, errors included, as for a replica the user cannot read and does not tell whether one exists. The number of ids is at most `MaxSessions` | `internal/domain/sessionlog/sessionlog.go`, `internal/service/logquery/sessions.go` |
| The replicas of the lines of a page are read once after the page is made, by session id or by replica group and runtime id, in a transaction that decides the request again with the same permission as the log query. A rejected decision fails the query; a user, project or domain scope, which narrows and does not reject, leaves out the replicas of what is no longer readable. A line with no recorded replica has a null `replicaId` | `internal/store/api/logquery`, `internal/service/logquery/sessions.go` |
