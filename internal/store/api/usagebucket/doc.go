// Package usagebucketstore is the store of the usage buckets that the API server reads: the
// buckets of a domain, a project and a user in a resource group. One Store reads one kind
// (usagebucket.Kind). The worker writes the rows; the API has no write.
//
//   - GlobalSearch and GlobalAggregate read every resource group, deleted ones included. The
//     gate is the global READ of the field rows (rbac.GlobalRequirement).
//   - ScopedSearch reads the buckets of the resource groups named. The gate is the READ of each
//     resource group, or the global READ (rbac.FieldRequirement), because the rows outlive
//     their resource group.
//   - BulkGet reads buckets by id under the READ of the resource group of each
//     (rbac.BulkFieldOwners). A bucket that does not exist and one the caller may not read are
//     the same failure for a caller that is not a superadmin.
//   - A bucket carries the usage and the capacity of its slots, read with the page.
//   - The order is period_start DESC by default. period_start has no index of its own: the
//     order by it is served by (resource_group_id, period_start) in a scoped search only.
//
// Every read declares ReadStandbyPermissionOnly (BEP-1094) and records no audit entry.
package usagebucketstore
