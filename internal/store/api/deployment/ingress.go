package deploymentstore

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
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

// routeOf is what the route of a deployment says of its ingress frontend.
type routeOf struct {
	dep  entity.DeploymentID
	open bool
	// port is the chosen port; nil is the first port of each revision.
	port *int32
}

// defaultGroup is the default group the frontend of the route is in.
func (s *Store) defaultGroup(ctx context.Context, tx pgx.Tx, open bool, op errcode.Operation) (entity.RuntimeID, error) {
	id, found, err := s.defaults.Default(ctx, tx, string(ingressgatewaygroup.PurposeOf(open)))
	if err != nil {
		return entity.RuntimeID{}, db.TranslateError(err, deployment.Type(), op)
	}
	if !found {
		return entity.RuntimeID{}, errcode.NewField(deployment.Type(), frontendField, op, errcode.InvalidInput).WithMsg("there is no default ingress gateway group")
	}
	return entity.RuntimeID{Type: ingressgatewaygroup.Type(), UUID: id}, nil
}

// createFrontend makes the frontend of a deployment that has none, when one of serving, the
// revisions that are active, can have an address.
func (s *Store) createFrontend(ctx context.Context, tx pgx.Tx, r routeOf, serving []deployment.RevisionPorts) error {
	if !slices.ContainsFunc(serving, func(p deployment.RevisionPorts) bool { return p.Addressable(r.port) }) {
		return nil
	}
	group, err := s.defaultGroup(ctx, tx, r.open, errcode.Create)
	if err != nil {
		return err
	}
	_, err = s.claim.Create(ctx, tx, ingressclaim.Input{
		Target: r.dep.Runtime(), TargetPort: intPort(r.port), Group: group, Protocol: ingressclaim.ProtocolHTTP,
	})
	return err
}

// listedFrontends are the frontends a create asks for and the ports of its first revision.
type listedFrontends struct {
	dep     entity.DeploymentID
	items   []deployment.FrontendInput
	serving []deployment.RevisionPorts
	// preset marks the list of a preset: a refusal names the preset, not the item.
	preset bool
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
	for _, i := range claimOrder(l.items) {
		f := l.items[i]
		var port *int
		if f.TargetPort != 0 {
			port = &f.TargetPort
		}
		in := ingressclaim.Input{
			Target: l.dep.Runtime(), TargetPort: port, Group: f.GroupID.Runtime(), Protocol: ingressclaim.ProtocolHTTP,
			Subdomain: f.Subdomain, Port: f.Port, Enforcement: ingressclaim.PortEnforcement(f.Enforcement),
			Path: deployment.FrontendPath(i),
		}
		if l.preset {
			in.Path, in.WholePath = presetRefusalPath, true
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

// presetRefusalPath is the field of the request a refusal of a list of a preset names: the
// preset is what the caller can change.
const presetRefusalPath = "initial_revision.revision_preset_id"

// presetList is the list of ingress frontends a preset gives a deployment.
type presetList struct {
	items []deployment.ComponentFrontend
	// routePort is the port the request chooses; nil is none.
	routePort *int32
	serving   []deployment.RevisionPorts
	// use is the domain and the project of the deployment.
	use ingressclaim.Use
	// path is the field path prefix of the refusals.
	path string
}

// presetFrontends returns the frontends a deployment is made with from the list of its preset,
// and refuses a group the domain and the project do not both allow, a port of an item that is
// not an HTTP port of the revision and two items on one port and group. An item with no port is
// on the route port, and is left out when that port, or the first one, is not HTTP. The result
// is not nil.
func (s *Store) presetFrontends(ctx context.Context, tx pgx.Tx, l presetList) ([]deployment.ComponentFrontend, error) {
	path := l.path + presetRefusalPath
	out := []deployment.ComponentFrontend{}
	type address struct {
		port  int32
		group ingressgatewaygroupentity.IngressGatewayGroupID
	}
	seen := map[address]bool{}
	for _, f := range l.items {
		use := l.use
		use.Group = f.GroupID.Runtime()
		if err := s.checkGroupUse(ctx, tx, use, path); err != nil {
			return nil, err
		}
		if f.TargetPort != nil {
			if err := deployment.CheckFrontendPort(errcode.Create, *f.TargetPort, l.serving); err != nil {
				return nil, errors.Join(err, entityext.FieldErrors{{Path: path, Rule: "invalid", Msg: "not an HTTP port of the revision"}})
			}
		} else if slices.ContainsFunc(l.serving, func(p deployment.RevisionPorts) bool { return !p.Addressable(l.routePort) }) {
			continue
		} else if l.routePort != nil {
			f.TargetPort = l.routePort
		}
		at := address{port: firstPort(l.serving), group: f.GroupID}
		if f.TargetPort != nil {
			at.port = *f.TargetPort
		}
		if seen[at] {
			const msg = "the preset names a port and an ingress gateway group more than once for the ports of the revision"
			return nil, errcode.NewField(deployment.Type(), frontendField, errcode.Create, errcode.InvalidInput).WithMsg(msg).
				Wrap(entityext.FieldErrors{{Path: path, Rule: "invalid", Msg: msg}})
		}
		seen[at] = true
		out = append(out, f)
	}
	return out, nil
}

// firstPort is the first port of the revision, and 0 when it is not known.
func firstPort(serving []deployment.RevisionPorts) int32 {
	for _, r := range serving {
		if p, _ := r.RoutePort(nil); p != nil {
			return p.Port
		}
	}
	return 0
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
	group, err := s.defaultGroup(ctx, tx, false, errcode.Create)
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

// lockDefaults takes the locks of both default marks, the authenticated one first, before the
// write of an item locks a group. A bulk update runs its items in one transaction: an item that
// waited for a mark while an earlier one held a group would deadlock with the move of that mark.
func (s *Store) lockDefaults(ctx context.Context, tx pgx.Tx) error {
	for _, purpose := range []ingressgatewaygroup.Purpose{ingressgatewaygroup.PurposeAuthenticated, ingressgatewaygroup.PurposePublic} {
		if _, _, err := s.defaults.Default(ctx, tx, string(purpose)); err != nil {
			return db.TranslateError(err, deployment.Type(), errcode.Update)
		}
	}
	return nil
}

// routeChange is the route of a deployment before and after an update, and the ports of its
// active revisions.
type routeChange struct {
	before, after routeOf
	serving       []deployment.RevisionPorts
}

// updateFrontend makes the frontend follow an update: a change of the public setting moves it
// to the default group of the setting, and a change of the port changes its backend. A change
// on a deployment that does not have exactly one frontend is a conflict.
func (s *Store) updateFrontend(ctx context.Context, tx pgx.Tx, c routeChange) error {
	open, port := c.before.open != c.after.open, !equalPorts(c.before.port, c.after.port)
	if !open && !port {
		return nil
	}
	if err := s.lockDefaults(ctx, tx); err != nil {
		return err
	}
	target := c.after.dep.Runtime()
	frontends, err := s.claim.Frontends(ctx, tx, target)
	if err != nil {
		return err
	}
	if len(frontends) != 1 {
		return deployment.Conflict(errcode.Update, "the deployment does not have exactly one ingress frontend")
	}
	id := frontends[0].ID
	if open {
		group, err := s.defaultGroup(ctx, tx, c.after.open, errcode.Update)
		if err != nil {
			return err
		}
		move := ingressclaim.Regroup{Target: target, Frontend: id, Group: group, Protocol: ingressclaim.ProtocolHTTP}
		if err := s.claim.Regroup(ctx, tx, move); err != nil {
			return err
		}
	}
	if !port {
		return nil
	}
	if err := deployment.CheckAddressedPort(errcode.Update, c.after.port, c.serving); err != nil {
		return err
	}
	return s.claim.SetTargetPort(ctx, tx, ingressclaim.TargetPort{Target: target, Frontend: id, Port: intPort(c.after.port)})
}

// frontendActivation is the activation of the revision next of the deployment of route, which
// serves current.
type frontendActivation struct {
	route   routeOf
	current uuid.NullUUID
	next    uuid.UUID
}

// activateFrontend makes a frontend for a deployment with none that activates a revision, and
// is a conflict while a releasing one holds the place of the frontend the revision needs. A
// revision that the frontend of the deployment cannot send to is a conflict while the served
// revision can take the frontend, and removes the frontend when it cannot: a rollout canceled
// back to it leaves the deployment with no frontend. The tokens of its ingress stay. With no served revision
// yet, it is a conflict while the deployment is open to the public or a replica that takes
// requests can take the frontend.
//
// The deployment row lock does not hold the replicas: the worker can give a replica traffic
// after they are read here.
func (s *Store) activateFrontend(ctx context.Context, tx pgx.Tx, a frontendActivation) error {
	next, err := s.revisionPorts(ctx, tx, errcode.Update, uuid.NullUUID{UUID: a.next, Valid: true})
	if err != nil {
		return err
	}
	target := a.route.dep.Runtime()
	frontends, err := s.claim.Frontends(ctx, tx, target)
	if err != nil {
		return err
	}
	if len(frontends) == 0 {
		// A releasing frontend holds its place until the worker removes it.
		releasing, err := s.claim.HasFrontends(ctx, tx, target)
		if err != nil {
			return err
		}
		if releasing {
			if slices.ContainsFunc(next, func(p deployment.RevisionPorts) bool { return p.Addressable(a.route.port) }) {
				return deployment.Conflict(errcode.Update,
					"the ingress frontend of the deployment is waiting to be removed; activate the revision again once its address is closed")
			}
			return nil
		}
		return s.createFrontend(ctx, tx, a.route, next)
	}
	addressable := func(p deployment.RevisionPorts) bool { return p.Addressable(a.route.port) }
	if !slices.ContainsFunc(next, func(p deployment.RevisionPorts) bool { return !addressable(p) }) {
		return nil
	}
	needed, err := s.frontendNeeded(ctx, tx, a, addressable)
	if err != nil {
		return err
	}
	if needed {
		return deployment.Conflict(errcode.Update, "the deployment has an ingress frontend and the revision has no HTTP port for it")
	}
	return s.claim.DeleteFrontends(ctx, tx, target)
}

// frontendNeeded says whether the frontend has to stay for what the deployment of a serves
// now, addressable telling the revisions that can take it.
func (s *Store) frontendNeeded(ctx context.Context, tx pgx.Tx, a frontendActivation, addressable func(deployment.RevisionPorts) bool) (bool, error) {
	ids := []uuid.NullUUID{a.current}
	if !a.current.Valid {
		if a.route.open {
			return true, nil
		}
		// A first rollout has replicas with traffic before it has a current revision.
		replicas, err := s.q.ListServingReplicaRevisions(ctx, tx, a.route.dep)
		if err != nil {
			return false, db.TranslateError(err, deployment.Type(), errcode.Update)
		}
		ids = replicas
	}
	served, err := s.revisionPorts(ctx, tx, errcode.Update, ids...)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(served, addressable), nil
}

func equalPorts(a, b *int32) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func intPort(p *int32) *int {
	if p == nil {
		return nil
	}
	v := int(*p)
	return &v
}
