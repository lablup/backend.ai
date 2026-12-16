// Package fairshare holds the types and the pure rules of the fair share and the usage bucket:
// the weight an administrator sets and the result the worker calculates for a domain, a
// project and a user in a resource group, the usage buckets the worker records, the filters,
// the inputs, the operations the gate decides and the calculation of the worker.
//
// A fair share and a usage bucket are field rows. The gate of a fair share is the resource
// group that owns it. A usage bucket has no foreign key, so it stays when its resource group,
// domain, project or user is deleted. The package does not open a transaction or run SQL.
package fairshare
