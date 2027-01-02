// Package agentstore is the store of the agent entity and of its resource field that the API
// server uses. A method runs one operation as
// one transaction through internal/store/api/pipeline: the gate decides, the body reads, calls
// the rule functions of internal/domain/agent and writes, and the audit record of a write
// commits with it (a read has none). There is no service layer.
//
//   - Get, BulkGet, Update, PartialBulkUpdate, Purge and PartialBulkPurge are one line each that
//     calls internal/store/api/standard with agentRows. An update writes `schedulable` only.
//     A purge needs the status LOST or TERMINATED and no kernel and no replica that refers to
//     the agent, ended ones included; it
//     deletes the runtime object and its observations with the row, and the resources, the
//     image relations and the session and deployment designations go with the row.
//   - Move changes the resource group and the owner scope in one transaction. It refuses an
//     agent that holds an active kernel, or that an unfinished session or deployment of another
//     group designates, unless force is set; then those sessions are set to be terminated and
//     the designations are deleted in the same transaction. An agent with a node label value,
//     and a group whose execution environment is not the one of the agent (none counts as a
//     value), are refused as a conflict, forced or not, and so is an agent that runs a replica
//     without a session that has not ended. The group is locked FOR SHARE before the
//     agent, the order of a node report, so its cluster does not change until the commit.
//   - GlobalSearch is a standard.GlobalSearch with agentRows, a standard.Filler that reads the
//     status and the resources of the page. ScopedSearch reads the agents of the resource groups
//     of the scope (a domain, a project or a user reads the groups related to it), and
//     ListUnderGroups is the list of ResourceGroup.agents. GlobalAggregate counts the agents by
//     status, resource group, schedulable and architecture.
//   - InstalledAgents reads agent_image_relations: the agents an image is installed on. The
//     images of an agent are searched by the image store (SearchInstalled).
//   - ResourceGlobalSearch, ResourceScopedSearch (the READ of each agent), ResourceGlobalAggregate and
//     ResourceScopedAggregates read the agent resources. A filter on the slot name, resource group,
//     status or schedulable takes equals and in, and the aggregate does not group by resource group.
//   - SearchSessions reads the sessions that have a current kernel on the agents (the READ of the
//     sessions in the scope of each agent). It filters and orders by the fields of the session
//     search and reads the rows with its own query, apart from the session store.
//   - SearchDevices reads the devices of the node of one agent (`agent_devices`) under the READ
//     of the agent, the gone ones included, newest first. The worker writes them.
//     BulkGetDevices reads them by their own id under the READ of the agent of each.
//   - ListDeviceSessions is a pipeline.ReadNestedSessions: one page of the sessions that have a kernel
//     that used a device of the node, ended sessions included, each session once. The caller needs
//     the READ of the agent, and a session it may not read is left out before the page is cut.
//     It filters and orders as SearchSessions does.
//   - PurgeImages inserts a pending row of `agent_image_purges`: a request to delete images from
//     the disk of an agent (a write on the agent entity type as a whole, a superadmin). It
//     answers with the agent. The row holds the canonical names of the images, in the order of
//     the request, and the flags. An image that does not exist is invalid input. The worker
//     sends the request to the runtime and ends the row; the rows go with the agent.
//   - The report an agent sends is stored by internal/store/worker/agent, not here: it has no
//     acting user and no gate.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package agentstore
