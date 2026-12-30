// Package ruletest gives the tests of a shared store, which import no entity domain and no store
// of a server, the domain rules and the reads of other layers that they check their SQL and their
// results against.
package ruletest

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/gpufit"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
	"github.com/lablup/backend.ai/internal/manager/roleseed"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/common/devicecount"
	"github.com/lablup/backend.ai/internal/store/common/ingressaddress"
)

// The values of the domain rules that a migration writes into rows.
const (
	DefaultNodeLabelKey   = executionenvironment.DefaultNodeLabelKey
	DefaultNodeLabelValue = executionenvironment.DefaultNodeLabelValue
	MaxTokenLifetime      = ingressfrontend.MaxTokenLifetime
)

// IngressRules are the format rules an ingress claim takes from its caller.
func IngressRules() ingressfrontend.Rules { return ingressfrontend.Rules{} }

// PublicFrontend returns the id of the frontend the rule of the public address picks.
func PublicFrontend(frontends []ingressaddress.Frontend) (uuid.UUID, bool) {
	publications := make([]ingressfrontend.Publication, len(frontends))
	for i, f := range frontends {
		publications[i] = ingressfrontend.Publication{
			ID: entity.NewFieldID[ingressid.Kind](f.ID), Port: f.Port, Position: f.Position,
			Public: f.Public, Default: f.Default, Releasing: f.Releasing, URL: f.URL,
		}
	}
	got, ok := ingressfrontend.PublicFrontendOf(publications)
	if !ok {
		return uuid.Nil, false
	}
	return got.ID.UUID(), true
}

// GPUNode counts an agent as an entity store does.
func GPUNode(a devicecount.Agent) gpufit.Node {
	devices := make([]gpufit.Device, len(a.Devices))
	for i, d := range a.Devices {
		devices[i] = gpufit.Device(d)
	}
	holds := make([]gpufit.Hold, len(a.Holds))
	for i, h := range a.Holds {
		holds[i] = gpufit.Hold(h)
	}
	return gpufit.NewNode(a.ID, devices, holds)
}

// IsModel reports whether a group of a node is of the device model. The nil id is the model of
// the groups with no model.
func IsModel(g gpufit.Group, model uuid.UUID) bool {
	want := gpufit.ModelID(model)
	if g.Model == nil || want == nil {
		return g.Model == want
	}
	return *g.Model == *want
}

// Owned returns what the permission gate of the API server grants the user on the entities.
func Owned(ctx context.Context, tx pgx.Tx, user requestctx.ActorUser, ids []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	return rbacstore.NewReader().Owned(ctx, tx, user, ids)
}

// RolePresets reads the role preset seed files of dir.
func RolePresets(dir string) ([]rolepreset.CreateInput, error) {
	return roleseed.Read(dir)
}
