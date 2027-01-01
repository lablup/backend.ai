// Package deployment holds the kinds and the ID types of the field rows of a deployment.
package deployment

import "github.com/lablup/backend.ai/internal/domain/entity"

// ReplicaGroupKind is the kind of a replica group, a field of a deployment. It has no node of
// its own in the permission graph; the kind types the id the worker and the history use.
type ReplicaGroupKind struct{}

// Type returns "replica_group".
func (ReplicaGroupKind) Type() entity.Type { return "replica_group" }

// ReplicaGroupID identifies a replica group.
type ReplicaGroupID = entity.ID[ReplicaGroupKind]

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
