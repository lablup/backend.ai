// Package logqueryservice runs the queries of session logs (Sessions) (BEP-1103). It checks the
// input and the cursor, asks the Authorizer for the decision of the scope and the log data
// sources, queries every data source through the LogStore and merges their lines in time order.
// It imports internal/domain, and reaches the database only through two interfaces it defines:
// the Authorizer, and the ReplicaReader that reads the replicas of the lines of a page.
//
// The answers of an error come in this order: the input and the cursor (400), the refusal of the
// scope, then the log store. A partial result is not returned: one data source that fails fails
// the query. A user that reads no session of a scope, and a query of a session with no main
// kernel that names no kernel, get an empty result and no store is queried.
//
// A query of one session whose kernels have a stored output is answered from it alone, with no
// log store and also with no log data source. Its lines have no time and no stream: the time
// range is not applied and a stream is refused (400). Its cursor holds a kernel and a line, and
// is not valid for the log stores, nor theirs for it (400). The \r at the end of a line is not
// part of its body.
//
// The data sources are queried one after another, as a service starts no goroutine, under one
// time limit. Each line holds the cursor that reads on after it: the position of the last line
// returned of each data source, and for newest first the upper time bound of the first page. The
// limits of Options hold for one query; the queries of a user that run at once are counted per
// Manager.
package logqueryservice
