// Package workeragent is the store of what the worker and the agent reports write to the agent
// tables, outside the API server: there is no acting user and no gate.
//
//   - Report stores a report an agent sent: the first report registers the agent (the resource
//     group the report names, else the default one, with its runtime object and its permission
//     graph node), a later one updates the observed columns, the capacities and the images when
//     it is newer than the stored observation. It never changes the resource group or
//     `schedulable`, and an older report changes nothing. A first report into a group with an
//     execution environment is a conflict; the group is read FOR SHARE, so its environment does
//     not change until the registration commits.
//   - ReportFromEnvironment is Report for a node an execution environment observed. It sets the
//     environment of the agent, and writes only while the lease of the environment is held with the
//     term of the write: the lease row is read FOR SHARE in the transaction, so a newer term
//     fences an older writer, and `observed_at` fences an older report. In an environment with a
//     node label key the agent keeps the value of the node and joins the group that selects it
//     (none: a new agent is not made, a known one keeps its group). In one without a key it joins
//     the group of the environment, and a new agent is not made when the environment has none. The agent and its graph node move at the next report at which
//     no unfinished session runs a kernel on it and no
//     replica without a session that has not ended runs on it.
//   - MarkLost sets the observed state of the runtime objects of agents that are alive or
//     restarting and whose last report is older than a time to `lost`, and adds the change to
//     the observation history. It does not move `observed_at`, so a later report of the agent is
//     still newer than the stored one and records `alive` again.
//   - A report with a device list writes the devices of the agent that differ (agent_devices),
//     in the transaction of the report, so an older report changes none. A device is found by its
//     UUID, else by its location. A stored device the list lacks gets `gone_at`, except in an unknown
//     pool; it uses its row again when it comes back. A driver, model name and memory seen for the
//     first time make a device model with its graph node in the public scope, once even when two
//     reports see it at the same time (an advisory lock for each). The names and the generation of
//     an existing device model are not changed.
//   - A merge of device models locks them before it changes a device. A report locks FOR KEY
//     SHARE, in the order of their ids, the device models that the device rows it writes have
//     before and after, before it locks an agent, capacity or device row. It reads them again
//     after the lock and, when a merge or a purge moved or removed one, releases the locks (a
//     savepoint) and starts again, making a device model a purge removed. A report that changes no
//     device locks none.
//   - After a report with a device list commits, a second transaction fills the empty device
//     model of the unended kernels that got a device of the agent, when all their devices have one
//     model and memory. It locks the device models and then the kernels, and skips a locked
//     kernel. A failure is logged; the report stays stored and the next one fills.
//   - PurgeGoneDevices deletes the devices gone for longer than a time that no kernel record
//     refers to (`routines/agentdevicepurge` calls it).
//   - PendingImagePurges reads the pending rows of `agent_image_purges`, and FinishImagePurge
//     ends one with the status `succeeded` or `failed` and the error of each image, once
//     (`routines/agentimagepurge` calls them).
package workeragent
