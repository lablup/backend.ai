package deploymentstore

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

// The ingress frontends of a deployment (BEP-1092). Each write runs under the row lock of the
// deployment, and reads the default group before it locks a group.

const frontendField = "ingress_frontend"

// defaultGroup is the default authenticated group, that of the frontend of a create with no
// list.
func (s *Store) defaultGroup(ctx context.Context, tx pgx.Tx) (entity.RuntimeID, error) {
	id, found, err := s.defaults.Default(ctx, tx, string(ingressgatewaygroup.PurposeAuthenticated))
	if err != nil {
		return entity.RuntimeID{}, db.TranslateError(err, deployment.Type(), errcode.Create)
	}
	if !found {
		return entity.RuntimeID{}, errcode.NewField(deployment.Type(), frontendField, errcode.Create, errcode.InvalidInput).WithMsg("there is no default ingress gateway group")
	}
	return entity.RuntimeID{Type: ingressgatewaygroup.Type(), UUID: id}, nil
}

// createFrontend makes the frontend of the first port of a new deployment in the default
// authenticated group, when one of serving, the revisions that are active, can have an address.
func (s *Store) createFrontend(ctx context.Context, tx pgx.Tx, dep entity.DeploymentID, serving []deployment.RevisionPorts) error {
	if !slices.ContainsFunc(serving, func(p deployment.RevisionPorts) bool { return p.Addressable(nil) }) {
		return nil
	}
	group, err := s.defaultGroup(ctx, tx)
	if err != nil {
		return err
	}
	_, err = s.claim.Create(ctx, tx, ingressclaim.Input{Target: dep.Runtime(), Group: group, Protocol: ingressclaim.ProtocolHTTP})
	return err
}

// listedFrontends are the frontends a create asks for and the ports of its first revision.
type listedFrontends struct {
	dep     entity.DeploymentID
	items   []deployment.FrontendInput
	serving []deployment.RevisionPorts
	// wholePath is the field of the list of a preset or a recipe, which a refusal names instead of
	// the item; empty for a list of the request.
	wholePath string
}

// createListed makes the frontends of a list; a target port of 0, which only a list of a
// preset has, is the first port of each revision. A refusal names the place of its item in the list,
// or the preset.
// They are claimed in the order of their group ids, the order a write of two groups locks them,
// so that neither such a write nor a create with the same items in another order deadlocks
// with this one.
// Two creates that cross names and ports, `(a, 443), (b, 8443)` and `(b, 443), (a, 8443)`, can
// still deadlock, which the run of the write again by pipeline ends.
func (s *Store) createListed(ctx context.Context, tx pgx.Tx, l listedFrontends) error {
	if err := checkListedPorts(l.items, l.serving, ""); err != nil {
		return err
	}
	made := &ingressclaim.NewIngresses{}
	for _, i := range claimOrder(l.items) {
		f := l.items[i]
		var port *int
		if f.TargetPort != 0 {
			port = &f.TargetPort
		}
		in := ingressclaim.Input{
			Target: l.dep.Runtime(), TargetPort: port, Group: f.GroupID.Runtime(), Protocol: ingressclaim.ProtocolHTTP,
			Subdomain: f.Subdomain, Port: f.Port, Enforcement: ingressclaim.PortEnforcement(f.Enforcement),
			Path: deployment.FrontendPath(i), Made: made,
		}
		if l.wholePath != "" {
			in.Path, in.WholePath = l.wholePath, true
		}
		_, err := s.claim.Create(ctx, tx, in)
		if err != nil {
			return err
		}
	}
	return nil
}

// claimOrder is the indexes of items by group id, then the strict ones before the preferred
// ones, port of the address, name and target port. A preferred item whose port is in use takes a
// free one, which must not be the port of a strict item of the same create.
func claimOrder(items []deployment.FrontendInput) []int {
	order := make([]int, len(items))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		x, y := items[a], items[b]
		g, h := x.GroupID.UUID(), y.GroupID.UUID()
		return cmp.Or(
			bytes.Compare(g[:], h[:]),
			cmp.Compare(claimRank(x), claimRank(y)),
			cmp.Compare(valueOr(x.Port, ingressfrontend.DefaultHTTPSPort), valueOr(y.Port, ingressfrontend.DefaultHTTPSPort)),
			cmp.Compare(valueOr(x.Subdomain, ""), valueOr(y.Subdomain, "")),
			cmp.Compare(x.TargetPort, y.TargetPort),
		)
	})
	return order
}

// claimRank puts the items that may take a free port after those that keep theirs.
func claimRank(f deployment.FrontendInput) int {
	if f.Enforcement == deployment.PortPreferred {
		return 1
	}
	return 0
}

func valueOr[T any](p *T, otherwise T) T {
	if p == nil {
		return otherwise
	}
	return *p
}

// presetRefusalPath and recipeRefusalPath are the fields of the request a refusal of a list of a
// preset or a recipe names: that is what the caller can change.
const (
	presetRefusalPath = "initial_revision.revision_preset_id"
	recipeRefusalPath = "recipe"
)

// presetList is the list of ingress frontends a preset gives a deployment.
type presetList struct {
	items   []deployment.ComponentFrontend
	serving []deployment.RevisionPorts
	// use is the domain and the project of the deployment.
	use ingressclaim.Use
	// path is the field path prefix of the refusals.
	path string
	// field is the field a refusal names, that of the preset when empty.
	field string
}

// presetFrontends returns the frontends a deployment is made with from the list of its preset
// or recipe (deployment.ListedFrontends).
func (s *Store) presetFrontends(ctx context.Context, tx pgx.Tx, l presetList) ([]deployment.ComponentFrontend, error) {
	path := l.path + cmp.Or(l.field, presetRefusalPath)
	listed := deployment.ListedFrontends{Items: l.items, Serving: l.serving, Path: path,
		Allowed: func(group ingressgatewaygroupentity.IngressGatewayGroupID) error {
			use := l.use
			use.Group = group.Runtime()
			return s.checkGroupUse(ctx, tx, use, path)
		},
	}
	return listed.Settle()
}

// componentAddresses is what the frontends of the deployment of a component are settled from.
type componentAddresses struct {
	listed []deployment.FrontendInput
	// preset is the list of the revision preset, read with no list.
	preset []deployment.ComponentFrontend
	// use is the domain and the project of the deployment.
	use   ingressclaim.Use
	ports deployment.RevisionPorts
	// path is the field path prefix of the refusals of the component.
	path string
	// kind names the input of the request that holds the revision, under path.
	kind deployment.DeploymentGroupComponentKind
}

// componentFrontends returns the frontends a component is stored with and refuses those the
// worker could not make: a port that is not an HTTP port of the revision, and a group the
// domain and the project do not both allow. With no list of the component the one of its
// preset is stored; with neither it checks the default group and stores none, not specified.
func (s *Store) componentFrontends(ctx context.Context, tx pgx.Tx, c componentAddresses) ([]deployment.ComponentFrontend, error) {
	if c.listed != nil {
		if err := checkListedPorts(c.listed, []deployment.RevisionPorts{c.ports}, c.path); err != nil {
			return nil, err
		}
		out := make([]deployment.ComponentFrontend, len(c.listed))
		for i, f := range c.listed {
			use := c.use
			use.Group = f.GroupID.Runtime()
			if err := s.checkGroupUse(ctx, tx, use, c.path+deployment.FrontendPath(i)+".ingress_gateway_group_id"); err != nil {
				return nil, err
			}
			port := int32(f.TargetPort)
			out[i] = deployment.ComponentFrontend{TargetPort: &port, GroupID: f.GroupID}
		}
		return out, nil
	}
	if c.preset != nil {
		return s.presetFrontends(ctx, tx, presetList{
			items: c.preset, serving: []deployment.RevisionPorts{c.ports}, use: c.use, path: c.path + string(c.kind) + "."})
	}
	if !c.ports.Addressable(nil) {
		return nil, nil
	}
	group, err := s.defaultGroup(ctx, tx)
	if err != nil {
		return nil, err
	}
	use := c.use
	use.Group = group
	return nil, s.checkGroupUse(ctx, tx, use, c.path+"ingress_frontends")
}

// checkGroupUse refuses a group the domain and the project do not both allow, naming the field
// at path.
func (s *Store) checkGroupUse(ctx context.Context, tx pgx.Tx, use ingressclaim.Use, path string) error {
	allowed, err := s.claim.Allowed(ctx, tx, use)
	if err != nil {
		return err
	}
	if !allowed {
		const msg = "the domain and the project of the target do not both allow the ingress gateway group"
		return errcode.NewField(deployment.Type(), frontendField, errcode.Create, errcode.InvalidInput).WithMsg(msg).
			Wrap(entityext.FieldErrors{{Path: path, Rule: "invalid", Msg: msg}})
	}
	return nil
}

// checkListedPorts refuses the port of an item that serving cannot take, naming its place under
// the field path prefix.
func checkListedPorts(items []deployment.FrontendInput, serving []deployment.RevisionPorts, prefix string) error {
	for i, f := range items {
		if f.TargetPort == 0 {
			continue
		}
		if err := deployment.CheckFrontendPort(errcode.Create, int32(f.TargetPort), serving); err != nil {
			path := prefix + deployment.FrontendPath(i) + ".target_port"
			return errors.Join(err, entityext.FieldErrors{{Path: path, Rule: "invalid", Msg: "not an HTTP port of the revision"}})
		}
	}
	return nil
}
