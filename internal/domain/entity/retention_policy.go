package entity

// RetentionPolicyKind is the entity kind of a retention policy.
type RetentionPolicyKind struct{}

// Type returns "retention_policy".
func (RetentionPolicyKind) Type() Type { return "retention_policy" }

// RetentionPolicyID identifies a retention policy.
type RetentionPolicyID = ID[RetentionPolicyKind]
