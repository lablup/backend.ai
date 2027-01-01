package executionenvironment

// Capabilities is what an execution environment can do. The worker records it in the database and
// the api reads it when it takes a request.
type Capabilities struct {
	// PlacesReplicas is an environment that chooses the node of a replica.
	PlacesReplicas bool
	// MultiContainerReplicas is a replica of several containers.
	MultiContainerReplicas bool
	// AutoScale is the rules of a target value.
	AutoScale bool
	// HostNetwork is a session that uses the network of its node.
	HostNetwork bool
	// PurgeImages is the purge of the images of a node.
	PurgeImages bool
}
