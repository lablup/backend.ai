// Package victorialogs is the data source plugin of VictoriaLogs (BEP-1103). Its kind is
// `victorialogs` and its signal `log`.
//
// The `config` holds `query_urls`, the http or https addresses of the instances that keep the same
// lines, with no user information, query string or fragment, and the `secret` the basic
// authentication (`username`, `password`).
//
// A query reads one instance: the addresses are tried in order, and the Position of a line names
// the one that answered by a hash, as a client holds it. A query with a Position reads that
// instance only and answers logquery.InstanceChanged when it cannot, its address no longer being in
// `query_urls` included.
//
// The conditions of a query go in `extra_stream_filters`, apart from the query text. The Contains
// of a filter is a LogsQL substring filter on a quoted string: its characters are text, and it
// matches anywhere in the body, case-sensitive.
//
// Lines are ordered by time, stream, record offset, output and body. A Position holds the time of
// its line and the number of lines of that time read so far, which the next page skips. A line
// that arrives late with a time already read can so be left out or repeated: the query service
// is to read no line newer than its limit of the ingest delay, which this relies on.
package victorialogs
