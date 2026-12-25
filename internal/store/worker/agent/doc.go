// Package workeragent is the store of what the worker and the agent reports write to the agent
// tables, outside the API server: there is no acting user and no gate.
//
//   - Report stores a report an agent sent: the first report registers the agent (the resource
//     group the report names, else the default one, with its runtime object and its permission
//     graph node), a later one updates the observed columns, the capacities and the images when
//     it is newer than the stored observation. It never changes the resource group or
//     `schedulable`, and an older report changes nothing.
//   - ReportFromEnvironment is Report for a node an execution environment observed. It sets the
//     environment of the agent, and writes only while the lease of the environment is held with the
//     term of the write: the lease row is read FOR SHARE in the transaction, so a newer term
//     fences an older writer, and `observed_at` fences an older report. In an environment with a
//     node label key the agent keeps the value of the node and joins the group that selects it
//     (none: a new agent is not made, a known one keeps its group). In one without a key it joins
//     the group of the environment, and a new agent is not made when the environment has none. The agent and its graph node move at the next report at which
//     no unfinished session runs a kernel on it.
//   - MarkLost sets the observed state of the runtime objects of agents that are alive or
//     restarting and whose last report is older than a time to `lost`, and adds the change to
//     the observation history. It does not move `observed_at`, so a later report of the agent is
//     still newer than the stored one and records `alive` again.
//   - PendingImagePurges reads the pending rows of `agent_image_purges`, and FinishImagePurge
//     ends one with the status `succeeded` or `failed` and the error of each image, once
//     (`routines/agentimagepurge` calls them).
package workeragent
