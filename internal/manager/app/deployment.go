package app

// deploymentSlot is the slot of the Deployment (REST tag deployments). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type deploymentSlot struct{ emptySlot }
