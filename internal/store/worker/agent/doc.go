// Package workeragent is the store of what the worker and the agent reports write to the agent
// tables, outside the API server: there is no acting user and no gate.
//
//   - Report stores a report an agent sent: the first report registers the agent (the resource
//     group the report names, else the default one, with its runtime object and its permission
//     graph node), a later one updates the observed columns, the capacities and the images when
//     it is newer than the stored observation. It never changes the resource group or
//     `schedulable`, and an older report changes nothing.
//   - ReportFromEnvironment is Report for a node an execution environment observed. It sets the
//     environment and the resourceVersion of the agent, and writes only while the lease of the
//     environment is held with the term of the write (and, when the write names one, while the
//     agent holds the resourceVersion it expects).
//   - MarkLost sets the observed state of the runtime objects of agents that are alive or
//     restarting and whose last report is older than a time to `lost`, and adds the change to
//     the observation history. It does not move `observed_at`, so a later report of the agent is
//     still newer than the stored one and records `alive` again.
//   - PendingImagePurges reads the pending rows of `agent_image_purges`, and FinishImagePurge
//     ends one with the status `succeeded` or `failed` and the error of each image, once
//     (`routines/agentimagepurge` calls them).
package workeragent
