// Package resourceallocationstore is the store of the resource allocations that the API server
// uses. A resource allocation is a field of a kernel or of a replica: one row for each of them
// and resource slot with the quantity it requested, held, reserved and used. The searches read
// the allocations of the kernels alone, and the aggregates read those of the replicas too: a
// replica that runs without a session (runtime_id is set) has the user (owner), project, domain
// and resource group of its deployment. A method runs one operation as
// one transaction through internal/store/api/pipeline: the gate decides, the body reads, and a
// read has no audit record. There is no service layer.
//
//   - Search reads every resource allocation of a kernel and Aggregate every resource allocation
//     (the global READ of the sessions).
//   - ScopedSearch reads the resource allocations of the kernels of the sessions named: the
//     READ of every session, or the global READ.
//   - ScopedAggregates answers one scope at a time (a session, a user, a project or a domain).
//     A session has no replica.
//     A scope the caller may not read has the reason in its entry and the others are answered.
//   - SearchOfSession reads the resource allocations of the current kernels of one session under
//     its READ. ScopedSearch of a session scope also reads the kernels of earlier runs.
//   - SearchOfKernel reads the resource allocations of one kernel. The kernel is named by its
//     id alone, so the gate reads its session first (rbac.FieldOwnerRequirement).
//   - EffectiveLimits, AdminEffectiveLimits and PresetAvailabilities compute what a user can
//     assign in a project and a resource group from the six resource policies of the user, the
//     project and the domain (each one's own and its assignment to the resource group), the
//     quantities the sessions in a holding state occupy as the scheduler counts them, and the
//     free resources of the agents of the resource group. A resource group that is not active, is
//     not assigned to both the project and its domain, or is used by a user that is not a member of
//     the project is not usable: EffectiveLimits and AdminEffectiveLimits return an empty result
//     and PresetAvailabilities is not found. A resource group, or a user on
//     AdminEffectiveLimits, that does not exist is not found for any caller that passes the gate.
//     A project that does not exist is not found for a superadmin and a monitor and forbidden for
//     a user without the READ of the project. The breakdown of the project is for a superadmin, a
//     monitor and a user with the READ of its sessions.
//
// A filter on the resource group, and the scope of a user, a project or a domain, are read
// into the kernel and replica ids they select, by queries for the kind of scope over the kernels,
// sessions, projects, replicas and deployments, before the search. It imports internal/domain and
// internal/store/common and internal/store/api.
package resourceallocationstore
