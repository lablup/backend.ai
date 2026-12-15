package entity

// ResourcePolicyKind is the entity kind of a resource policy.
type ResourcePolicyKind struct{}

// Type returns "resource_policy".
func (ResourcePolicyKind) Type() Type { return "resource_policy" }

// ResourcePolicyID identifies a resource policy.
type ResourcePolicyID = ID[ResourcePolicyKind]
