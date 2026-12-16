// Package usagebucket holds the types and the pure rules of the usage buckets: the usage of a
// domain, a project and a user in a resource group over a period, the filter, the order, the
// inputs of the searches and the aggregate, and the operations the gate decides.
//
// A usage bucket is a field row the worker writes. It has no foreign key, so it stays when its
// resource group, domain, project or user is deleted. The package does not open a transaction
// or run SQL.
package usagebucket
