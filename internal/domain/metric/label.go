package metric

// LabelPrefix starts the name of every label the server sets on a series (BEP-1097).
const LabelPrefix = "backendai_"

// The labels the series of a session have, one per kind of scope and one for its kernel.
const (
	LabelDomain        = LabelPrefix + "domain_id"
	LabelProject       = LabelPrefix + "project_id"
	LabelResourceGroup = LabelPrefix + "resource_group_id"
	LabelUser          = LabelPrefix + "user_id"
	LabelDeployment    = LabelPrefix + "deployment_id"
	LabelSession       = LabelPrefix + "session_id"
	LabelKernel        = LabelPrefix + "kernel_id"
	LabelAgent         = LabelPrefix + "agent_id"
	// LabelWorkload is the session id on the series of a session and the deployment id on those of
	// a replica without one. Series of a session recorded before the label have none.
	LabelWorkload = LabelPrefix + "workload_id"
	// LabelSessionlessDeployment is the deployment id on the series of a replica without a session.
	// The series of a session do not have it.
	LabelSessionlessDeployment = LabelPrefix + "sessionless_deployment_id"
)
