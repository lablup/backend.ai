// Package metricqueryservice runs the PromQL queries of session metrics (Sessions) and of node
// metrics (Agents) and lists their metric names and label values (BEP-1097). The Engine both
// share checks the query and its cost, asks the store for the decision of the scope, adds the
// conditions of the scope to every series selector and sends the printed query to the metric
// store of the data source the store chose and read. A list of names or values sends the same conditions
// as the `match[]` of the label values API. It imports internal/domain and the PromQL parser, and
// reaches the database only through the SessionStore and AgentStore it defines.
//
// The answers of an error come in this order: the refusal of the scope, the limits of the request
// (400), then a data source whose secret cannot be read (503).
//
// A query is refused (400) when it does not parse (experimental functions, aggregators and
// syntax included), and when it could show a series under another scope or read outside its own:
//
//   - A matcher of a label the server fixes to one value that is not the server's condition. A
//     matcher of another label stays beside the conditions, `backendai_session_id` included where
//     the server's condition on it is a list or `!=""`.
//   - `label_replace`, `label_join` and `count_values` that write a `backendai_` label.
//   - An equality matcher of a `backendai_` label the server does not set inside `absent` or
//     `absent_over_time`: the answer takes its value as a label.
//   - A subquery of over 11000 points: the span of the query and the ranges down to the subquery,
//     over its step (the shorter of the query step and 1m when it names none).
//   - A rewritten query over Options.MaxRewrittenBytes. The metric store has to take a query of
//     that length (-search.maxQueryLen of VictoriaMetrics, 16384 by default).
//
// A user that reads no session of a scope gets a condition no series meets, so the metric store
// answers the query as PromQL does over no series. A query that reads times outside the years 1
// to 9999 is refused.
//
// A list of label values takes only a label of the Labels of its domain package, none of which
// is a `backendai_` one. It reads one hour before its end when it names no start, and holds at
// most Options.MaxValues values.
//
// The limits of Options hold for one query or list. Those of a user that run at once are counted
// in the Engine, so both kinds count together and each Manager counts on its own. The query text
// is not logged and a read records no audit entry; the errors hold no text of the metric store.
package metricqueryservice
