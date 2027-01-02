package executionenvironment

import "github.com/lablup/backend.ai/internal/domain/entity"

// Capabilities is what an execution environment can do. The worker records it in the database and
// the api reads it when it takes a request.
type Capabilities struct {
	// PlacesReplicas is an environment that chooses the node of a replica.
	PlacesReplicas bool `json:"places_replicas"`
	// MultiContainerReplicas is a replica of several containers.
	MultiContainerReplicas bool `json:"multi_container_replicas"`
	// AutoScale is the rules of a target value.
	AutoScale bool `json:"auto_scale"`
	// HostNetwork is a session that uses the network of its node.
	HostNetwork bool `json:"host_network"`
	// PurgeImages is the purge of the images of a node.
	PurgeImages bool `json:"purge_images"`
}

// OneContainerReplicas reports an environment that places replicas and runs each as one
// container.
func (c Capabilities) OneContainerReplicas() bool {
	return c.PlacesReplicas && !c.MultiContainerReplicas
}

// ReplicaEnvironments are the execution environments of one server at one moment, as the replica
// groups are run: the built ones, and of them those that place their replicas. A registered
// environment that is not in Built has no runtime there, as one whose connection failed or one
// not read yet. A nil Built takes every environment as built.
type ReplicaEnvironments struct {
	Placing []entity.ExecutionEnvironmentID
	Built   []entity.ExecutionEnvironmentID
}
