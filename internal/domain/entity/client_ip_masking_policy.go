package entity

// ClientIPMaskingPolicyKind is the entity kind of a client IP masking policy.
type ClientIPMaskingPolicyKind struct{}

// Type returns "client_ip_masking_policy".
func (ClientIPMaskingPolicyKind) Type() Type { return "client_ip_masking_policy" }

// ClientIPMaskingPolicyID identifies a client IP masking policy.
type ClientIPMaskingPolicyID = ID[ClientIPMaskingPolicyKind]
