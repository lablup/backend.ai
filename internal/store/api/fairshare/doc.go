// Package fairsharestore is the store of the fair share of a domain, a project and a user that
// the API server uses. A fair share is a field of its resource group: the gate is the resource
// group, and a fair share has no node of its own.
//
//   - GlobalSearch reads the rows that exist, after the global read.
//   - ScopedSearch reads the fair share of every target (every domain, every project, every
//     member of a project) in the resource groups, after the READ of each resource group.
//     A target with no row has the default fair share. The page is cut by fairshare.Select.
//   - BulkGet reads fair shares by key, under the READ of the resource group of each; a key
//     with no row is the default fair share of a target that exists.
//   - Upsert and AtomicBulkUpsert set the weight under the UPDATE of the resource group and
//     create the row when there is none. The result the worker calculated is not written.
//
// The effective weight of a row with no weight is the default weight of the scheduling profile
// of the resource group.
package fairsharestore
