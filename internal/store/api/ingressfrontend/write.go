package ingressfrontendstore

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/ingressfrontend/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

// CreateFrontend adds a frontend to an ingress of a deployment with the UPDATE of the ingress,
// pending and with no URL. A group the domain and the project of the deployment do not both
// allow, a port of the ingress the active revisions do not have as an HTTP port, an active revision
// with no ports for an ingress with no port and an ingress of a session are invalid input. A terminating deployment, an ingress whose deletion is wanted, a name or a
// strict port in use and a second frontend of the port in the group are a conflict. A frontend
// of the first port of an active revision and one of the ingress with no port count as the same
// port.
func (s *Store) CreateFrontend(ctx context.Context, in ingressfrontend.CreateInput) (ingressfrontend.FrontendInfo, error) {
	return s.pend(pipeline.Write(ctx, s.env, createWrite{s: s, in: in}))
}

// pend wakes the deployment worker after a committed write that left a frontend pending.
func (s *Store) pend(v ingressfrontend.FrontendInfo, err error) (ingressfrontend.FrontendInfo, error) {
	if err == nil {
		s.wakeup.Notify(deployment.Type())
	}
	return v, err
}

type createWrite struct {
	s  *Store
	in ingressfrontend.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: ingressfrontend.CreateOperation(), Read: ingressfrontend.GetIngressOperation()}
}

func (w createWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	if _, err := w.s.backendOfIngress(ctx, tx, w.in.IngressID); err != nil {
		return nil, err
	}
	return []entity.RuntimeID{w.in.IngressID.Runtime()}, nil
}

func (w createWrite) AuditDetail() string {
	return "ingress frontend of ingress " + w.in.IngressID.String()
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (ingressfrontend.FrontendInfo, error) {
	backend, err := w.lockIngress(ctx, tx)
	if err != nil {
		return ingressfrontend.FrontendInfo{}, err
	}
	id, err := w.s.claim.Create(ctx, tx, ingressclaim.Input{
		Target: backend.target, TargetPort: backend.port, Group: w.in.GroupID.Runtime(),
		Protocol: ingressclaim.ProtocolHTTP, Subdomain: w.in.Subdomain, Port: w.in.Port,
		Enforcement: ingressclaim.PortEnforcement(w.in.Enforcement), IngressID: w.in.IngressID.UUID(),
	})
	if err != nil {
		return ingressfrontend.FrontendInfo{}, err
	}
	items, err := w.s.byID(ctx, tx, entity.DeploymentKind{}.Type(), []ingressfrontendid.FrontendID{entity.NewFieldID[ingressfrontendid.Kind](id)})
	if err != nil {
		return ingressfrontend.FrontendInfo{}, err
	}
	if len(items) == 0 {
		return ingressfrontend.FrontendInfo{}, errcode.NewEntity(ingressfrontendid.Kind{}.FieldType(), errcode.Create, errcode.Internal).WithMsg("the new row is not read")
	}
	return items[0], nil
}

// backendOfIngress is the target and the target port of an ingress.
type backendOfIngress struct {
	target entity.RuntimeID
	// port is nil for the first port of the revision, and for a session.
	port *int
}

func (s *Store) backendOfIngress(ctx context.Context, tx pgx.Tx, id ingress.IngressID) (backendOfIngress, error) {
	typ, op := ingressfrontendid.Kind{}.FieldType(), errcode.Create
	rows, err := s.q.ListIngressesByID(ctx, tx, []uuid.UUID{id.UUID()})
	if err != nil {
		return backendOfIngress{}, db.TranslateError(err, typ, op)
	}
	if len(rows) == 0 {
		return backendOfIngress{}, errcode.NewEntity(ingress.Kind{}.Type(), op, errcode.NotFound)
	}
	out := backendOfIngress{target: entity.RuntimeID{Type: entity.Type(rows[0].EntityType), UUID: rows[0].EntityID}}
	if rows[0].TargetPort.Valid {
		out.port = new(int(rows[0].TargetPort.Int32))
	}
	return out, nil
}

// lockIngress locks the deployment and then the ingress and checks that the ingress can take a
// frontend in the group. The backend it returns is read under the locks: a change of the route
// port of the deployment changes the port of the backend.
func (w createWrite) lockIngress(ctx context.Context, tx pgx.Tx) (backendOfIngress, error) {
	typ, op := deployment.Type(), errcode.Create
	backend, err := w.s.backendOfIngress(ctx, tx, w.in.IngressID)
	if err != nil {
		return backend, err
	}
	if backend.target.Type != typ {
		return backend, errcode.NewEntity(ingressfrontendid.Kind{}.FieldType(), op, errcode.InvalidInput).
			WithMsg("the ingress is not one of a deployment")
	}
	cur, err := w.s.q.LockDeploymentOfFrontend(ctx, tx, entity.NewID[entity.DeploymentKind](backend.target.UUID))
	if err != nil {
		return backend, db.TranslateError(err, typ, op)
	}
	if err := deployment.CheckUpdatable(deployment.DesiredState(cur.DesiredState)); err != nil {
		return backend, err
	}
	purged, err := w.s.q.LockIngressOfFrontend(ctx, tx, w.in.IngressID.UUID())
	switch {
	case err != nil:
		return backend, db.TranslateError(err, ingress.Kind{}.Type(), op)
	case purged:
		return backend, errcode.NewEntity(ingress.Kind{}.Type(), op, errcode.Conflict).WithMsg("the ingress is being deleted")
	}
	// The first read named the target, which does not change; the port may have.
	backend, err = w.s.backendOfIngress(ctx, tx, w.in.IngressID)
	if err != nil {
		return backend, err
	}
	serving, err := w.s.revisionPorts(ctx, tx, []uuid.NullUUID{cur.CurrentRevisionID, cur.TargetRevisionID})
	if err != nil {
		return backend, err
	}
	return backend, w.checkPort(ctx, tx, backend, serving)
}

// checkPort checks the port of the ingress against the active revisions. Each form of the first
// port is on a backend of its own, so the claim does not see a frontend of the other one in the
// group.
func (w createWrite) checkPort(ctx context.Context, tx pgx.Tx, backend backendOfIngress, serving []deployment.RevisionPorts) error {
	op := errcode.Create
	others, err := otherPortForms(op, backend.port, serving)
	if err != nil {
		return err
	}
	return w.s.checkOtherForm(ctx, tx, otherForm{op: op, deployment: backend.target.UUID, forms: others, group: w.in.GroupID})
}

// otherForm is a look for a frontend of the other form of the first port in a group.
type otherForm struct {
	op         errcode.Operation
	deployment uuid.UUID
	forms      []pgtype.Int4
	group      ingressgatewaygroup.IngressGatewayGroupID
}

// checkOtherForm refuses a group that has a frontend of the port in its other form.
func (s *Store) checkOtherForm(ctx context.Context, tx pgx.Tx, in otherForm) error {
	typ := deployment.Type()
	for _, port := range in.forms {
		found, err := s.q.HasFrontendOfPort(ctx, tx, sqlgen.HasFrontendOfPortParams{
			DeploymentID: in.deployment, Port: port, IngressGatewayGroupID: in.group,
		})
		if err != nil {
			return db.TranslateError(err, typ, in.op)
		}
		if found {
			const msg = "the port already has an address in the ingress gateway group"
			return errcode.NewField(typ, "ingress_frontend", in.op, errcode.Conflict).WithMsg(msg).
				Wrap(entityext.FieldErrors{{Path: "ingress_gateway_group_id", Rule: "in_use", Msg: msg}})
		}
	}
	return nil
}

// otherPortForms checks the port of an ingress, nil for the first port, against serving, the
// active revisions. The first port of a revision has two forms, nil and its number, and it
// returns those that port does not name. op is the operation of a refusal.
func otherPortForms(op errcode.Operation, port *int, serving []deployment.RevisionPorts) ([]pgtype.Int4, error) {
	if port != nil {
		if err := deployment.CheckFrontendPort(op, int32(*port), serving); err != nil {
			return nil, err
		}
		first := func(r deployment.RevisionPorts) bool {
			return len(r.Ports) > 0 && int(r.Ports[0].Port) == *port
		}
		if slices.ContainsFunc(serving, first) {
			return []pgtype.Int4{{}}, nil
		}
		return nil, nil
	}
	if err := deployment.CheckFirstPort(op, serving); err != nil {
		return nil, err
	}
	var others []pgtype.Int4
	for _, r := range serving {
		if len(r.Ports) > 0 {
			others = append(others, pgtype.Int4{Int32: r.Ports[0].Port, Valid: true})
		}
	}
	return others, nil
}

// revisionPorts reads the ports of the revisions of ids that are set.
func (s *Store) revisionPorts(ctx context.Context, tx pgx.Tx, ids []uuid.NullUUID) ([]deployment.RevisionPorts, error) {
	typ, op := deployment.Type(), errcode.Create
	var list []uuid.UUID
	for _, id := range ids {
		if id.Valid {
			list = append(list, id.UUID)
		}
	}
	models, err := s.q.ListFrontendRevisionModels(ctx, tx, list)
	if err != nil {
		return nil, db.TranslateError(err, typ, op)
	}
	ports, err := s.q.ListFrontendRevisionPorts(ctx, tx, list)
	if err != nil {
		return nil, db.TranslateError(err, typ, op)
	}
	out := make([]deployment.RevisionPorts, 0, len(models))
	for _, m := range models {
		r := deployment.RevisionPorts{NamesModel: m.NamesModel}
		for _, p := range ports {
			if p.DeploymentRevisionID == m.ID {
				r.Ports = append(r.Ports, deployment.Port{Port: p.Port, Protocol: deployment.PortProtocol(p.Protocol)})
			}
		}
		out = append(out, r)
	}
	return out, nil
}
