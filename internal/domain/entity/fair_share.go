package entity

// DomainFairShareKind is the field kind of a row of domain_fair_shares. Its owner is the
// resource group.
type DomainFairShareKind struct{}

// FieldType returns "domain_fair_share".
func (DomainFairShareKind) FieldType() Type { return "domain_fair_share" }

// ProjectFairShareKind is the field kind of a row of project_fair_shares. Its owner is the
// resource group.
type ProjectFairShareKind struct{}

// FieldType returns "project_fair_share".
func (ProjectFairShareKind) FieldType() Type { return "project_fair_share" }

// UserFairShareKind is the field kind of a row of user_fair_shares. Its owner is the resource
// group.
type UserFairShareKind struct{}

// FieldType returns "user_fair_share".
func (UserFairShareKind) FieldType() Type { return "user_fair_share" }
