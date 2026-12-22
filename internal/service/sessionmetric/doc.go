// Package sessionmetricservice runs a PromQL query of session metrics (BEP-1097): it checks the
// query and its cost, asks the store for the decision of the scope, adds the conditions of the
// scope to every series selector and sends the printed query to the metric store of the data
// source the store chose. It imports internal/domain and the PromQL parser, and reaches the
// database only through the Store interface it defines.
//
// A query is refused (400) when it does not parse (experimental functions, aggregators and
// syntax included), and when it could show a series under another scope or read outside its own:
//
//   - A matcher of a `backendai_` label the server sets that is not the server's condition. A
//     matcher of another `backendai_` label only narrows the query and stays. In a scope read by
//     session ids, `backendai_session_id="<id of the list>"` narrows the list and stays.
//   - `label_replace`, `label_join` and `count_values` that write a `backendai_` label.
//   - An equality matcher of a `backendai_` label the server does not set inside `absent` or
//     `absent_over_time`: the answer takes its value as a label.
//
// The limits of Options hold for one query. The queries of a user that run at once are counted
// in the process, so each Manager counts on its own. The query text is not logged and a read
// records no audit entry; the errors hold no text of the metric store.
package sessionmetricservice
