package entity

// DeploymentKind is the entity kind of a deployment.
type DeploymentKind struct{}

// Type returns "deployment".
func (DeploymentKind) Type() Type { return "deployment" }

// DeploymentID identifies a deployment.
type DeploymentID = ID[DeploymentKind]
