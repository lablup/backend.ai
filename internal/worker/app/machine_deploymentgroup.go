package app

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// deploymentGroupSlot is the slot of the Machine of `deployment_groups`, which is not built.
type deploymentGroupSlot struct{}

func (deploymentGroupSlot) table() string { return "deployment_groups" }

func (deploymentGroupSlot) entityType() entity.Type { return deploymentgroup.Kind{}.Type() }

func (deploymentGroupSlot) built() bool { return false }

func (deploymentGroupSlot) register(*reconcile.Worker, machineDeps) error { return nil }
