package entity

// DeploymentPresetKind is the entity kind of a deployment preset.
type DeploymentPresetKind struct{}

// Type returns "deployment_preset".
func (DeploymentPresetKind) Type() Type { return "deployment_preset" }

// DeploymentPresetID identifies a deployment preset.
type DeploymentPresetID = ID[DeploymentPresetKind]
