package ingressfrontendstore

import (
	"bytes"
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/ingressfrontend/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

// CreateIngress makes an ingress of a deployment and its frontends, pending and with no address,
// in one transaction. It needs the UPDATE of the deployment and the CREATE of an ingress in its
// project. No deployment of the id and one the caller may not read are the same invalid input,
// except for a superadmin, who gets NotFound. A port that has an ingress, one with no frontend
// included, is a conflict: the ingress with no port and the one with the number of the first port
// of an active revision count as the same port.
func (s *Store) CreateIngress(ctx context.Context, in ingressfrontend.CreateIngressInput) (ingressfrontend.Ingress, error) {
	if err := ingressfrontend.ValidateCreateIngress(in); err != nil {
		return ingressfrontend.Ingress{}, err
	}
	project, err := pipeline.ReadPublic(ctx, s.env, deploymentProjectRead{q: s.q, id: in.DeploymentID})
	if err != nil {
		return ingressfrontend.Ingress{}, err
	}
	v, err := pipeline.Write(ctx, s.env, ingressWrite{s: s, in: in, project: project})
	if err != nil {
		return ingressfrontend.Ingress{}, err
	}
	s.wakeup.Notify(deployment.Type())
	return v, nil
}

// deploymentProjectRead reads the project of a deployment before the write, to name the scope the gate
// decides. A deployment does not move to another project. One that is not there has none.
type deploymentProjectRead struct {
	q  *sqlgen.Queries
	id entity.DeploymentID
}

func (deploymentProjectRead) Operation() rbac.Operation { return deployment.GetOperation().Operation }

func (deploymentProjectRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r deploymentProjectRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) (uuid.NullUUID, error) {
	id, found, err := db.Optional(r.q.GetProjectOfDeployment(ctx, tx, r.id))
	if err != nil {
		return uuid.NullUUID{}, db.TranslateError(err, deployment.Type(), errcode.Create)
	}
	return uuid.NullUUID{UUID: id.UUID(), Valid: found}, nil
}

type ingressWrite struct {
	s       *Store
	in      ingressfrontend.CreateIngressInput
	project uuid.NullUUID
}

func (ingressWrite) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: ingressfrontend.CreateIngressOperation(), Read: deployment.GetOperation()}
}

// References are the CREATE of an ingress in the project. A deployment that is not there has no
// project, and the main requirement refuses it.
func (w ingressWrite) References() []rbac.Requirement {
	if !w.project.Valid {
		return nil
	}
	project := entity.NewID[entity.ProjectKind](w.project.UUID).Runtime()
	return []rbac.Requirement{rbac.ScopeRequirement{Op: ingressfrontend.CreateIngressInProjectOperation(), Scopes: []entity.RuntimeID{project}}}
}

func (w ingressWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	_, found, err := db.Optional(w.s.q.GetProjectOfDeployment(ctx, tx, w.in.DeploymentID))
	switch {
	case err != nil:
		return nil, db.TranslateError(err, deployment.Type(), errcode.Create)
	case !found:
		return nil, errcode.NewEntity(deployment.Type(), errcode.Create, errcode.NotFound)
	}
	return []entity.RuntimeID{w.in.DeploymentID.Runtime()}, nil
}

func (ingressWrite) AuditTargets(v ingressfrontend.Ingress) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Write locks the deployment and then the ingress gateway groups in the order of their ids.
func (w ingressWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (ingressfrontend.Ingress, error) {
	var none ingressfrontend.Ingress
	if err := w.lockDeployment(ctx, tx); err != nil {
		return none, err
	}
	frontends := make([]uuid.UUID, 0, len(w.in.Frontends))
	made := &ingressclaim.NewIngresses{}
	for _, i := range groupOrder(w.in.Frontends) {
		f := w.in.Frontends[i]
		id, err := w.s.claim.Create(ctx, tx, ingressclaim.Input{
			Target: w.in.DeploymentID.Runtime(), TargetPort: w.in.TargetPort, Group: f.GroupID.Runtime(),
			Protocol: ingressclaim.ProtocolHTTP, Subdomain: f.Subdomain, Port: f.Port,
			Enforcement: ingressclaim.PortEnforcement(f.Enforcement), Path: ingressfrontend.FrontendPath(i), Made: made,
		})
		if err != nil {
			return none, err
		}
		frontends = append(frontends, id)
	}
	return w.s.ingressOfNewFrontend(ctx, tx, deployment.Type(), frontends[0])
}

// lockDeployment locks the deployment and checks that it can take an ingress of the port.
func (w ingressWrite) lockDeployment(ctx context.Context, tx pgx.Tx) error {
	typ, op := deployment.Type(), errcode.Create
	cur, err := w.s.q.LockDeploymentOfFrontend(ctx, tx, w.in.DeploymentID)
	if err != nil {
		return db.TranslateError(err, typ, op)
	}
	if err := deployment.CheckUpdatable(deployment.DesiredState(cur.DesiredState)); err != nil {
		return err
	}
	serving, err := w.s.revisionPorts(ctx, tx, []uuid.NullUUID{cur.CurrentRevisionID, cur.TargetRevisionID})
	if err != nil {
		return err
	}
	// A refusal of the port names target_port, the one left out too: it is the first port, and
	// naming another one answers it.
	forms, err := otherPortForms(errcode.Create, w.in.TargetPort, serving)
	if err != nil {
		return errors.Join(err, entityext.FieldErrors{{Path: "target_port", Rule: "invalid", Msg: "the revision cannot take the port"}})
	}
	var port pgtype.Int4
	if w.in.TargetPort != nil {
		port = pgtype.Int4{Int32: int32(*w.in.TargetPort), Valid: true}
	}
	taken, err := w.s.q.ListBackendPortsOfDeployment(ctx, tx, w.in.DeploymentID.UUID())
	if err != nil {
		return db.TranslateError(err, typ, op)
	}
	forms = append(forms, port)
	if slices.ContainsFunc(taken, func(p pgtype.Int4) bool { return slices.Contains(forms, p) }) {
		const msg = "the deployment already has an ingress of the port"
		return errcode.NewEntity(ingress.Kind{}.Type(), op, errcode.Conflict).WithMsg(msg).
			Wrap(entityext.FieldErrors{{Path: "target_port", Rule: "in_use", Msg: msg}})
	}
	return nil
}

// ingressOfNewFrontend reads the new ingress of a target of the type by one of its frontends.
func (s *Store) ingressOfNewFrontend(ctx context.Context, tx pgx.Tx, target entity.Type, frontend uuid.UUID) (ingressfrontend.Ingress, error) {
	id := entity.NewFieldID[ingressfrontendid.Kind](frontend)
	items, err := s.byID(ctx, tx, target, []ingressfrontendid.FrontendID{id})
	if err != nil {
		return ingressfrontend.Ingress{}, err
	}
	if len(items) == 0 {
		return ingressfrontend.Ingress{}, errcode.NewEntity(ingress.Kind{}.Type(), errcode.Create, errcode.Internal).WithMsg("the new row is not read")
	}
	return ingressRows{s: s}.Read(ctx, tx, items[0].IngressID, errcode.Create)
}

// groupOrder is the indexes of items by group id, the order a write of two groups locks them.
func groupOrder(items []ingressfrontend.CreateInput) []int {
	order := make([]int, len(items))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int {
		x, y := items[a].GroupID.UUID(), items[b].GroupID.UUID()
		return bytes.Compare(x[:], y[:])
	})
	return order
}
