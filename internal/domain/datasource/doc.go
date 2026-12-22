// Package datasource holds the types of a data source (BEP-1097): a store of metrics or logs that
// is registered in the database. A data source is a global object that is neither an entity nor a
// field, so it has no permission type (BEP-1102). The package does not open a transaction or run
// SQL.
package datasource
