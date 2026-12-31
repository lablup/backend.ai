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
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

// CreateIngress makes an ingress of a deployment and its frontends, pending and with no address,
// in one transaction. With no target port and an ingress of the first port there, the frontends
// are added to that one: its ingress with no port, else that of the number of the first port of
// an active revision, and a conflict when two numbers have one. It needs the UPDATE of the
// deployment and, for a new ingress, the CREATE of an ingress in its project, or else the UPDATE
// of the ingress added to. No deployment of the id and one the caller may not read are the same
// invalid input, except for a superadmin, who gets NotFound. A target port that has an ingress,
// one with no frontend included, is a conflict: the ingress with no port and the one with the
// number of the first port of an active revision count as the same port.
func (s *Store) CreateIngress(ctx context.Context, in ingressfrontend.CreateIngressInput) (ingressfrontend.Ingress, error) {
	if err := ingressfrontend.ValidateCreateIngress(in); err != nil {
		return ingressfrontend.Ingress{}, err
	}
	before, err := pipeline.ReadPublic(ctx, s.env, ingressTargetRead{s: s, in: in})
	if err != nil {
		return ingressfrontend.Ingress{}, err
	}
	v, err := pipeline.Write(ctx, s.env, ingressWrite{s: s, in: in, before: before})
	if err != nil {
		return ingressfrontend.Ingress{}, err
	}
	s.wakeup.Notify(deployment.Type())
	return v, nil
}

// ingressTarget is what the gate of a create of an ingress asks about.
type ingressTarget struct {
	// project is that of the deployment, which does not move. One that is not there has none.
	project uuid.NullUUID
	first   firstPortIngress
}

// firstPortIngress is the ingress of the first port a create with no target port adds to.
type firstPortIngress struct {
	id uuid.NullUUID
	// ambiguous reports two ingresses that are each one of the first port.
	ambiguous bool
}

// ingressTargetRead reads the target of a create before the write, to name what the gate decides.
// The write reads it again under the lock of the deployment.
type ingressTargetRead struct {
	s  *Store
	in ingressfrontend.CreateIngressInput
}

func (ingressTargetRead) Operation() rbac.Operation { return deployment.GetOperation().Operation }

func (ingressTargetRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r ingressTargetRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) (ingressTarget, error) {
	var out ingressTarget
	got, found, err := db.Optional(r.s.q.GetDeploymentOfIngress(ctx, tx, r.in.DeploymentID))
	switch {
	case err != nil:
		return out, db.TranslateError(err, deployment.Type(), errcode.Create)
	case !found:
		return out, nil
	}
	out.project = uuid.NullUUID{UUID: got.ProjectID.UUID(), Valid: true}
	if r.in.TargetPort != nil {
		return out, nil
	}
	serving, err := r.s.revisionPorts(ctx, tx, []uuid.NullUUID{got.CurrentRevisionID, got.TargetRevisionID})
	if err != nil {
		return out, err
	}
	out.first, err = r.s.findFirstPortIngress(ctx, tx, r.in.DeploymentID, serving)
	return out, err
}

// findFirstPortIngress returns the ingress of the first port of the deployment: the one with no
// port, else the one with the number of the first port of a revision of serving.
func (s *Store) findFirstPortIngress(ctx context.Context, tx pgx.Tx, id entity.DeploymentID, serving []deployment.RevisionPorts) (firstPortIngress, error) {
	var none firstPortIngress
	backends, err := s.q.ListBackendsOfDeployment(ctx, tx, id.UUID())
	if err != nil {
		return none, db.TranslateError(err, deployment.Type(), errcode.Create)
	}
	var numbered []uuid.UUID
	for _, b := range backends {
		if !b.Port.Valid {
			return firstPortIngress{id: uuid.NullUUID{UUID: b.IngressID.UUID(), Valid: true}}, nil
		}
		isFirst := func(r deployment.RevisionPorts) bool { return len(r.Ports) > 0 && r.Ports[0].Port == b.Port.Int32 }
		if slices.ContainsFunc(serving, isFirst) {
			numbered = append(numbered, b.IngressID.UUID())
		}
	}
	switch len(numbered) {
	case 0:
		return none, nil
	case 1:
		return firstPortIngress{id: uuid.NullUUID{UUID: numbered[0], Valid: true}}, nil
	}
	return firstPortIngress{ambiguous: true}, nil
}

type ingressWrite struct {
	s      *Store
	in     ingressfrontend.CreateIngressInput
	before ingressTarget
}

func (ingressWrite) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: ingressfrontend.CreateIngressOperation(), Read: deployment.GetOperation()}
}

// References are the UPDATE of the ingress added to, else the CREATE of an ingress in the
// project. A deployment that is not there has no project, and the main requirement refuses it.
// An ambiguous first port asks neither: the write is refused.
func (w ingressWrite) References() []rbac.Requirement {
	switch {
	case !w.before.project.Valid, w.before.first.ambiguous:
		return nil
	case w.before.first.id.Valid:
		id := entity.NewID[ingress.Kind](w.before.first.id.UUID).Runtime()
		return []rbac.Requirement{rbac.SingleRequirement{Op: ingressfrontend.AddToIngressOperation(), ID: id}}
	}
	project := entity.NewID[entity.ProjectKind](w.before.project.UUID).Runtime()
	return []rbac.Requirement{rbac.ScopeRequirement{Op: ingressfrontend.CreateIngressInProjectOperation(), Scopes: []entity.RuntimeID{project}}}
}

func (w ingressWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	_, found, err := db.Optional(w.s.q.GetDeploymentOfIngress(ctx, tx, w.in.DeploymentID))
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

// Write locks the deployment, then the ingress added to and then the ingress gateway groups in
// the order of their ids.
func (w ingressWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (ingressfrontend.Ingress, error) {
	var none ingressfrontend.Ingress
	serving, err := w.lockDeployment(ctx, tx)
	if err != nil {
		return none, err
	}
	add, err := w.addition(ctx, tx, serving)
	if err != nil {
		return none, err
	}
	frontends := make([]uuid.UUID, 0, len(w.in.Frontends))
	made := &ingressclaim.NewIngresses{}
	for _, i := range groupOrder(w.in.Frontends) {
		f := w.in.Frontends[i]
		if add.ingress != uuid.Nil {
			look := otherForm{
				op: errcode.Create, deployment: w.in.DeploymentID.UUID(), forms: add.otherForms, group: f.GroupID,
				path: ingressfrontend.FrontendPath(i) + ".",
			}
			if err := w.s.checkOtherForm(ctx, tx, look); err != nil {
				return none, err
			}
		}
		id, err := w.s.claim.Create(ctx, tx, ingressclaim.Input{
			Target: w.in.DeploymentID.Runtime(), TargetPort: add.port, Group: f.GroupID.Runtime(),
			Protocol: ingressclaim.ProtocolHTTP, Subdomain: f.Subdomain, Port: f.Port,
			Enforcement: ingressclaim.PortEnforcement(f.Enforcement), Path: ingressfrontend.FrontendPath(i), Made: made,
			IngressID: add.ingress,
		})
		if err != nil {
			return none, err
		}
		frontends = append(frontends, id)
	}
	return w.s.ingressOfNewFrontend(ctx, tx, deployment.Type(), frontends[0])
}

// lockDeployment locks the deployment, checks that it can take an ingress of the port and
// returns its active revisions.
func (w ingressWrite) lockDeployment(ctx context.Context, tx pgx.Tx) ([]deployment.RevisionPorts, error) {
	typ, op := deployment.Type(), errcode.Create
	cur, err := w.s.q.LockDeploymentOfFrontend(ctx, tx, w.in.DeploymentID)
	if err != nil {
		return nil, db.TranslateError(err, typ, op)
	}
	if err := deployment.CheckUpdatable(deployment.DesiredState(cur.DesiredState)); err != nil {
		return nil, err
	}
	return w.s.revisionPorts(ctx, tx, []uuid.NullUUID{cur.CurrentRevisionID, cur.TargetRevisionID})
}

// ingressAddition is where the frontends of a create go.
type ingressAddition struct {
	// ingress is the one added to, nil for a new ingress.
	ingress uuid.UUID
	// port is that of the backend, nil for the first port.
	port *int
	// otherForms are the forms of the port that the backend of the ingress added to does not hold.
	otherForms []pgtype.Int4
}

// addition checks the port against serving and returns where the frontends go.
func (w ingressWrite) addition(ctx context.Context, tx pgx.Tx, serving []deployment.RevisionPorts) (ingressAddition, error) {
	var none ingressAddition
	forms, err := w.portForms(w.in.TargetPort, serving)
	if err != nil {
		return none, err
	}
	if w.in.TargetPort != nil {
		return ingressAddition{port: w.in.TargetPort}, w.checkPortFree(ctx, tx, forms)
	}
	first, err := w.s.findFirstPortIngress(ctx, tx, w.in.DeploymentID, serving)
	switch {
	case err != nil:
		return none, err
	case first.ambiguous:
		return none, ingressConflict("two ingresses of the deployment are of the first port: add the frontend to one of them")
	case first != w.before.first:
		// The gate decided on what the read before the write found.
		return none, ingressConflict("the ingresses of the deployment changed: try again")
	case !first.id.Valid:
		return none, nil
	}
	purged, err := w.s.q.LockIngressOfFrontend(ctx, tx, first.id.UUID)
	switch {
	case err != nil:
		return none, db.TranslateError(err, ingress.Kind{}.Type(), errcode.Create)
	case purged:
		return none, ingressConflict("the ingress is being deleted")
	}
	backend, err := w.s.backendOfIngress(ctx, tx, entity.NewID[ingress.Kind](first.id.UUID))
	if err != nil {
		return none, err
	}
	others, err := w.portForms(backend.port, serving)
	if err != nil {
		return none, err
	}
	return ingressAddition{ingress: first.id.UUID, port: backend.port, otherForms: others}, nil
}

// portForms is otherPortForms with the refusal of the port naming target_port, the one left out
// too: it is the first port, and naming another one answers it.
func (w ingressWrite) portForms(port *int, serving []deployment.RevisionPorts) ([]pgtype.Int4, error) {
	forms, err := otherPortForms(errcode.Create, port, serving)
	if err != nil {
		return nil, errors.Join(err, entityext.FieldErrors{{Path: "target_port", Rule: "invalid", Msg: "the revision cannot take the port"}})
	}
	return forms, nil
}

// checkPortFree refuses a target port that has an ingress, others being its other forms.
func (w ingressWrite) checkPortFree(ctx context.Context, tx pgx.Tx, others []pgtype.Int4) error {
	backends, err := w.s.q.ListBackendsOfDeployment(ctx, tx, w.in.DeploymentID.UUID())
	if err != nil {
		return db.TranslateError(err, deployment.Type(), errcode.Create)
	}
	forms := append(others, pgtype.Int4{Int32: int32(*w.in.TargetPort), Valid: true})
	for _, b := range backends {
		if !slices.Contains(forms, b.Port) {
			continue
		}
		const msg = "the deployment already has an ingress of the port"
		return errcode.NewEntity(ingress.Kind{}.Type(), errcode.Create, errcode.Conflict).WithMsg(msg).
			Wrap(entityext.FieldErrors{{Path: "target_port", Rule: "in_use", Msg: msg}})
	}
	return nil
}

func ingressConflict(msg string) error {
	return errcode.NewEntity(ingress.Kind{}.Type(), errcode.Create, errcode.Conflict).WithMsg(msg)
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
