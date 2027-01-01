---
name: v2-session-log-decisions
type: decision-table
description: "Decisions of the session log query: the cursor, the store position, the session scope defaults"
scope: internal/domain/sessionlog
keywords: [session log, cursor, log data source, LogSource, logquery]
sources:
  - internal/domain/logquery
  - internal/service/logquery
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: stable
---

# Session log query decisions

The design of the query is in [BEP-1103](../../../proposals/BEP-1103-v2-logs.md). These are the decisions of its contract.

| Decision | Where it is fixed |
|---|---|
| A cursor holds the position of each data source and a hash of the scope, time range, kernels, stream, contained text and order. The number of lines is not part of it, so it may change between pages | `internal/domain/sessionlog/cursor.go` |
| A cursor also holds the upper time bound of the query, chosen at the first page of a newest first query and not part of the hash. An oldest first query takes none, to read on a running session | `internal/domain/sessionlog/cursor.go` |
| The global scope takes the condition that the session id label is not empty, so the logs of nodes in the same store are not read. A `Condition` with no value and no `Present` is rejected before a plugin | `internal/domain/sessionlog/sessionlog.go`, `internal/datasourceplugin/logs.go` |
| A cursor is not signed. The hash keeps it from being read with other conditions by mistake and grants nothing: the scope conditions come from the permission decision of each request, and the query service takes the earliest of the upper bound, the Until of the input and the limit of the ingest delay. A plugin checks its position as input of a client | `internal/domain/sessionlog/cursor.go`, `internal/domain/logquery/query.go` |
| The defaults of a session scope (main kernels, start and end of the session) come with the decision, which reads them in its transaction, so the service reads the database once | `internal/domain/sessionlog/sessionlog.go` |
| The contained text matches anywhere in the body of a line, inside a word too, and case-sensitive. Word matching would not find `rro` in `error` | `internal/domain/logquery/query.go` |
| `logquery` makes the ids of a line from their text and the errors of a position, so a plugin imports no `domain/entity` | `internal/domain/logquery/plugin.go` |
