// Package logqueryservice runs the queries of session logs (Sessions) (BEP-1103). It checks the
// input and the cursor, asks the Authorizer for the decision of the scope and the log data
// sources, queries every data source through the LogStore and merges their lines in time order.
// It imports internal/domain, and reaches the database only through the Authorizer it defines.
//
// The answers of an error come in this order: the input and the cursor (400), the refusal of the
// scope, then the log store. A partial result is not returned: one data source that fails fails
// the query. A user that reads no session of a scope, and a query of a session with no main
// kernel that names no kernel, get an empty result and no store is queried.
//
// The data sources are queried one after another, as a service starts no goroutine, under one
// time limit. Each line holds the cursor that reads on after it: the position of the last line
// returned of each data source, and for newest first the upper time bound of the first page. The
// limits of Options hold for one query; the queries of a user that run at once are counted per
// Manager.
//
// Deny is the Authorizer that refuses every query.
package logqueryservice
