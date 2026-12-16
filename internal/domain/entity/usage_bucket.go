package entity

// DomainUsageBucketKind is the field kind of a row of domain_usage_buckets. The row has no
// foreign key, so it stays when its resource group or domain is deleted.
type DomainUsageBucketKind struct{}

// FieldType returns "domain_usage_bucket".
func (DomainUsageBucketKind) FieldType() Type { return "domain_usage_bucket" }

// DomainUsageBucketID identifies a row of domain_usage_buckets.
type DomainUsageBucketID = FieldID[DomainUsageBucketKind]

// ProjectUsageBucketKind is the field kind of a row of project_usage_buckets.
type ProjectUsageBucketKind struct{}

// FieldType returns "project_usage_bucket".
func (ProjectUsageBucketKind) FieldType() Type { return "project_usage_bucket" }

// ProjectUsageBucketID identifies a row of project_usage_buckets.
type ProjectUsageBucketID = FieldID[ProjectUsageBucketKind]

// UserUsageBucketKind is the field kind of a row of user_usage_buckets.
type UserUsageBucketKind struct{}

// FieldType returns "user_usage_bucket".
func (UserUsageBucketKind) FieldType() Type { return "user_usage_bucket" }

// UserUsageBucketID identifies a row of user_usage_buckets.
type UserUsageBucketID = FieldID[UserUsageBucketKind]
