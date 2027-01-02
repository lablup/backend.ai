// Package domainstore is the store of the domain entity that the API server uses. A
// method runs one operation as one transaction through internal/store/api/pipeline: the gate decides, the body reads, calls the
// rule functions of internal/domain/domain and writes, and the audit record of the
// operation commits with it (a read has none). There is no service layer.
//
//   - Create is an row.CreateWithRoles spec: the row, the permission graph node, the preset
//     roles and the global scope that owns and governs the domain. It then records the first
//     state (NULL to ready) in the transition history, in the same transaction. The domain may
//     use the default authenticated ingress gateway group (internal/store/common/ingressuse).
//     In the same transaction Create makes the model-store project of the domain, with no
//     creator and no members: an row.CreateWithRoles spec that the domain and the global scope
//     own and govern, with the default project policies shared with READ, the first state and
//     the use of the same ingress gateway group. With no default project policy the
//     project has no policy and nothing is shared. The audit entry names the domain alone.
//   - Get, BulkGet, Update, PartialBulkUpdate, SoftDelete, Restore, Purge, their partial bulk
//     forms and GlobalSearch are one line each that calls internal/store/api/standard with
//     domainRows, the row interfaces of the domain table.
//   - Get, BulkGet and GlobalSearch read after the gate and record no audit entry. Each
//     declares its read target (BEP-1094): GlobalSearch is ReadStandby, and Get and BulkGet
//     read the primary. RegistryStore.GlobalSearch and RegistryStore.List are ReadStandby, and
//     RegistryStore.BulkGet reads the primary.
//     GlobalSearch returns the ready domains when the filter, or a filter nested in it, names no `state`.
//   - GlobalAggregate computes the values of the domains in total and by group (ReadStandby, the
//     gate and the filter of GlobalSearch, so the count of the total is the total of a search
//     with the same filter). The query is built by search.Spec.Aggregate.
//   - Update is a row.Update spec with a guard that names a domain whose purge is
//     requested or under way a conflict.
//   - SoftDelete and Restore are a row.Update spec that changes state (and deleted_at), and
//     Purge is a row.RequestPurge spec that sets desired_state to purged on a deleted
//     domain. Each has a guard that names the conflict; standard records the change in
//     transition_history (a lifecycle row for state, a request row for desired_state). A
//     repeated request writes and records nothing. The worker sets state to purging and
//     cleans up after a purge.
//   - RegistryStore.PartialBulkLink and RegistryStore.PartialBulkUnlink are a pipeline.WriteBulk run
//     each (rbac.BulkRelations), on a list of domain and registry pairs: the permission is asked of the domain and
//     of the registry of each pair, and a pair with a refused end is in Failed. Each pair runs in
//     a savepoint, names a domain whose purge is requested or under way a conflict, and relates
//     (row.CreateRelation) or unrelates (row.PurgeRelation) the pair. A pair related already is a
//     conflict, and a pair that is not related is not found. One audit row names each pair's
//     ends as scopes.
//   - RegistryStore.Link and RegistryStore.Unlink are a pipeline.Write run each (rbac.RelationRequirement), on one pair: the permission
//     is asked of both ends (CREATE for the link, SOFT_DELETE for the unlink), and the body is the
//     one of a pair of the partial bulk methods. A pair related already is a conflict of the
//     link, and the unlink of a pair that is not related is not found.
//   - RegistryStore.BulkGet is a pipeline.ReadBulk (rbac.BulkRelations) of the pairs a `node` asks: READ on both
//     ends, a pair with a refused end or that is not related is in Failed, and no audit entry.
//   - RegistryStore.GlobalSearch is a standard.GlobalSearch (rbac.GlobalRequirement) of the relation rows with registryRows (a superadmin or a monitor).
//   - RegistryStore.List is a pipeline.ReadNested: one page of the relations under each domain in one
//     statement. READ on the domain, and a relation whose registry the acting user cannot read is
//     left out before the page is cut. The relation filter of the domain search (some, every,
//     none, exists) is an Exists on the relation table.
//   - The PartialBulk methods run one item at a time in a savepoint, decide each item
//     with Gate.Bulk and record an audit entry per item.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package domainstore
