// Package deployment holds the kinds and the ID types of the revision, the auto scaling rule and
// the replica of a deployment.
package deployment

import "github.com/lablup/backend.ai/internal/domain/entity"

// RevisionKind is the field kind of a row of deployment_revisions. The owner of a row is its
// deployment.
type RevisionKind struct{}

// FieldType returns "deployment_revision".
func (RevisionKind) FieldType() entity.Type { return "deployment_revision" }

// RevisionID identifies a revision.
type RevisionID = entity.FieldID[RevisionKind]

// AutoScalingRuleKind is the field kind of a row of deployment_auto_scaling_rules.
type AutoScalingRuleKind struct{}

// FieldType returns "deployment_auto_scaling_rule".
func (AutoScalingRuleKind) FieldType() entity.Type { return "deployment_auto_scaling_rule" }

// AutoScalingRuleID identifies an auto scaling rule.
type AutoScalingRuleID = entity.FieldID[AutoScalingRuleKind]

// ReplicaKind is the kind of a replica, a field of a deployment that serves through one session.
type ReplicaKind struct{}

// Type returns the replica type.
func (ReplicaKind) Type() entity.Type { return "replica" }

// ReplicaID identifies a replica.
type ReplicaID = entity.ID[ReplicaKind]
