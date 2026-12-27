// Package resourcegroupstore is the store of the resource group entity that the API server
// uses. A method runs one operation as one transaction through internal/store/api/pipeline:
// the gate decides, the body reads, calls the rule functions of
// internal/domain/resourcegroup and writes, and the audit record of the operation commits
// with it (a read has none). There is no service layer.
//
//   - Create is a row.Create spec: the row and the permission graph node, created in the
//     global scope. A create with no scheduling profile takes the default one.
//   - The cluster and the node label values are written through store/common/groupcluster.
//     Naming a cluster needs the READ of it (References), and the cluster of a group with an
//     agent cannot be set, changed or cleared. A read returns both; the searches read the values
//     of a page in one query.
//   - Get, BulkGet and GlobalSearch are one line each that calls internal/store/api/standard
//     with resourceGroupRows.
//   - Update is a pipeline.Writer whose References hold the superadmin gate of the profile
//     fields and the READ of the cluster. PartialBulkUpdate runs an item that sets a profile
//     field or the cluster as an Update, and the other items through standard.PartialBulkUpdate.
//   - Purge and PartialBulkPurge call standard.PurgeNow and standard.PartialBulkPurgeNow, which
//     delete the row at once. A resource group that an agent, a session, a deployment, a
//     deployment revision or a session template names, or that belongs to an execution environment,
//     is a conflict. The resource group has no state.
//   - The filter reads the relations of the resource group with search.Relation: domains,
//     projects and users over their relation tables, sessions and deployments over their
//     resource_group_id column. The filter of a session or a deployment is the one of its
//     store, copied (sessionFilterCond, deploymentFilterCond) without the filters of its
//     relations. It counts the deleted and the disabled rows. ScopedSearch, ListUnder and
//     SearchUsable limit the domains, projects, users, sessions and deployments the filter reads
//     to the ones the acting user may read (FilterRelatedOperation); GlobalSearch and
//     GlobalAggregate do not.
//   - GlobalAggregate computes the values in total and by group (search.Spec.Aggregate).
//   - Info reads the resources of resource groups from their alive, schedulable agents whose node label
//     value, if any, they select (pipeline.ReadBulk), and counts their GPU devices per device
//     model and memory with store/common/devicecount and domain/gpufit.
//   - ScopedSearch searches the resource groups of the domains, projects and users named
//     through search.Spec.ScopeLinks over the three relation tables. The relation, not an
//     assignment, makes a resource group visible to a scope.
//   - SearchUsable searches the active resource groups assigned to a project and to its domain
//     (usableCond), behind the READ of the project.
//   - ListUnder reads the resource groups of one parent, the list field under a parent, with pipeline.ReadUnder.
//     The gate is that of ScopedSearch, but a parent scope in which the acting user lacks the READ
//     of the child type has an empty page, not Forbidden.
//   - Domains, Projects and Users return a RelationStore: Link, Unlink, BulkGet,
//     PartialBulkLink and PartialBulkUnlink write the relation row through row.CreateRelation
//     and row.PurgeRelation (the scope governs the resource group), and GlobalSearch and List
//     read it.
//   - StorageVolumes returns the store of the relation of a resource group and a storage
//     volume: Link, Unlink, Update, Enable, Disable, BulkGet, GlobalSearch and List. It writes
//     no permission graph edge; one volume of a group is the default (a second is a conflict).
//   - ListSessions reads the ids of the sessions of resource groups, one page for each, behind
//     the READ of each resource group, with the READ of each session as a condition of the
//     statement (pipeline.ReadNestedSessions).
//   - DomainAssignments, ProjectAssignments and UserAssignments return an AssignmentStore whose
//     Replace replaces the resource policy and session profile assignments of a scope in one
//     transaction, behind the update bit of the resource policy type on the global singleton.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package resourcegroupstore
