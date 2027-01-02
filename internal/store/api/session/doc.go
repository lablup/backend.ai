// Package sessionstore is the store of the session entity, and of its kernel groups and kernels
// as the fields it owns, that the API server uses. A method runs one operation as one
// transaction through internal/store/api/pipeline: the gate decides, the body reads, calls the
// rule functions of internal/domain/session and writes, and the audit record of the operation
// commits with it (a read has none).
//
//   - Get, BulkGet, Update, PartialBulkUpdate and GlobalSearch are one line each that calls
//     internal/store/api/standard with sessionRows.
//   - Create writes the session, its kernel groups, kernels, requested allocations,
//     dependencies and designated agents, the apps of the main kernel (session.Apps, from the
//     label of its image as it is at the create), with runsImageCommand the ENTRYPOINT and CMD of the
//     image of each kernel group (a Conflict when they are not saved), the permission graph node (owned and governed by the
//     project and the user) and the first state and desired state history rows. A device model a
//     kernel group asks for must have a device, gone or not, on an agent of the resource group.
//     No READ of the model is asked: every user reads the device models. A create from a recipe
//     needs its READ, holds its row, refuses a deleted one and stores the revision, the
//     configuration and the changed fields. It refuses a required and enabled slot requested as
//     0 (resourceopts.RequiredSlotRefusal) after the profiles filled the request. Of the
//     ingress frontends it names (session.PlanFrontends) it makes those of an app with a name or
//     a port through ingressclaim, and keeps the group of another app in `session_apps`. It locks
//     the groups before it checks them, so an unlink or a purge of one waits for the commit. An
//     empty list, unlike one left out, stores `ingress_on_app_start` false. A purge of a kept
//     group sets it NULL. Every mount, those a session profile fills in too, needs the READ of
//     its vfolder, and a read write one its UPDATE; the user of the session may then mount it with
//     that permission (vfolder.CheckMount, values of store/common/vfoldermount) and holds the
//     UPDATE for a read write one, else Forbidden.
//     The asked permission is read with vfolder.RequestedMountPermission.
//   - Terminate and PartialBulkTerminate write desired_state terminated (and force_requested_at
//     for a force) on a session that is not finished and record the desired state change. The
//     worker moves the state.
//   - Stop and Start write desired_state stopped and running on an interactive session, record
//     the change and wake the worker; a request for the desired state it has already changes
//     nothing.
//   - StartApp and StopApp write a pending row of `session_app_requests` for the main kernel of a
//     running session and supersede the pending one of the same app, under the lock of the session
//     row. They need the UPDATE of the session. After the commit they wake the routine of the
//     worker with the entity type `session_app_request`. A StartApp of an HTTP app with no
//     ingress also makes it through ingressclaim in the same transaction, needs the CREATE of
//     an ingress in the project too, and then wakes with the entity type `session` as well. When
//     the ingress is deleted between the read before the write and the lock of the session row,
//     it is a conflict.
//   - ListAppRequests searches those rows of one session with pipeline.ReadUnder, and
//     GetAppRequest reads one by id. Both need the READ of the session: the search of a session
//     the caller may not read has an empty page, and the get is refused. Each request, those
//     StartApp and StopApp return too, has the id of the ingress of its app, nil when the app
//     has none. The store does not decide the READ of that ingress: the API answers it to a
//     caller with that READ, and to another one GraphQL answers `ingress` null and REST leaves
//     `ingress_id` out, with the rest of the request.
//   - ScopedSearch and MySearch read the sessions of domains, projects and users the gate
//     passed; the sessions of a domain are those of its projects.
//   - ListUnder reads the sessions of one parent, the list field under a parent, with pipeline.ReadUnder.
//     The gate is that of ScopedSearch, but a parent scope in which the acting user lacks the READ
//     of the child type has an empty page, not Forbidden.
//   - GlobalAggregate and ScopedAggregates count the sessions in total and for each group.
//   - ComputeSchedule reads the agents of a resource group, their devices and holds, and decides
//     with session.Placement whether each kernel of a session that would be created fits, and on
//     which device model. It follows the placement of the worker (FindAgents and domain/gpufit)
//     and checks no resource policy.
//   - Details reads, among the rest, why each pending session waits (`session_wait_reasons`).
//     The kind needs the READ of the session alone. The message of a dependency needs the READ of
//     the session it names, and the message of a limit the READ of every resource policy of the
//     limit's scope that applies to the session; without it the message is nil. Each is decided
//     in one Gate.Bulk for all sessions. The limit message holds the policy value as of when
//     the reason was written and the decision uses the policies that apply now, so until the
//     reason is written again it may show the value of a former policy.
//   - KernelGroups and Kernels read the fields of one session under its READ.
//   - KernelDevicesOf and BulkGetKernelDevices read `kernel_devices` under the READ of the
//     session. The identity and the location of a device (agent device id, UUID, driver, pool,
//     name, attributes) are filled only when the acting user may read its agent, decided in one
//     Gate.Bulk for all agents. A kernel with unknown devices (session.KernelDeviceRecord) has a
//     nil list.
package sessionstore
