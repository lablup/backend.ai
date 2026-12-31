package ingressfrontendstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/ingressfrontend/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

// CreateSessionIngress makes the ingress of an HTTP app of a session and its frontends, pending
// and with no URL, in one transaction. It needs the UPDATE of the session and the CREATE of an
// ingress in its project. No session of the id and one the caller may not read are the same
// invalid input, except for a superadmin, who gets NotFound. A replica session is invalid input,
// and one that has ended or is being terminated is a conflict; a stopped one takes the ingress.
// The failures of the app and the addresses are those of ingressclaim.Writer.CreateAppIngress.
func (s *Store) CreateSessionIngress(ctx context.Context, in ingressfrontend.CreateSessionIngressInput) (ingressfrontend.Ingress, error) {
	if err := ingressfrontend.ValidateCreateSessionIngress(in); err != nil {
		return ingressfrontend.Ingress{}, err
	}
	project, err := pipeline.ReadPublic(ctx, s.env, sessionProjectRead{q: s.q, id: in.SessionID})
	if err != nil {
		return ingressfrontend.Ingress{}, err
	}
	v, err := pipeline.Write(ctx, s.env, sessionIngressWrite{s: s, in: in, project: project})
	if err != nil {
		return ingressfrontend.Ingress{}, err
	}
	s.wakeup.Notify(session.Type())
	return v, nil
}

// sessionProjectRead reads the project of a session before the write, to name the scope the gate
// decides. A session does not move to another project. One that is not there has none.
type sessionProjectRead struct {
	q  *sqlgen.Queries
	id entity.SessionID
}

func (sessionProjectRead) Operation() rbac.Operation { return session.GetOperation().Operation }

func (sessionProjectRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r sessionProjectRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) (uuid.NullUUID, error) {
	id, found, err := db.Optional(r.q.GetProjectOfSession(ctx, tx, r.id.UUID()))
	if err != nil {
		return uuid.NullUUID{}, db.TranslateError(err, session.Type(), errcode.Create)
	}
	return uuid.NullUUID{UUID: id, Valid: found}, nil
}

type sessionIngressWrite struct {
	s       *Store
	in      ingressfrontend.CreateSessionIngressInput
	project uuid.NullUUID
}

func (sessionIngressWrite) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: ingressfrontend.CreateSessionIngressOperation(), Read: session.GetOperation()}
}

// References are the CREATE of an ingress in the project. A session that is not there has no
// project, and the main requirement refuses it.
func (w sessionIngressWrite) References() []rbac.Requirement {
	if !w.project.Valid {
		return nil
	}
	project := entity.NewID[entity.ProjectKind](w.project.UUID).Runtime()
	return []rbac.Requirement{rbac.ScopeRequirement{Op: session.CreateIngressOperation(), Scopes: []entity.RuntimeID{project}}}
}

func (w sessionIngressWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	_, found, err := db.Optional(w.s.q.GetProjectOfSession(ctx, tx, w.in.SessionID.UUID()))
	switch {
	case err != nil:
		return nil, db.TranslateError(err, session.Type(), errcode.Create)
	case !found:
		return nil, errcode.NewEntity(session.Type(), errcode.Create, errcode.NotFound)
	}
	return []entity.RuntimeID{w.in.SessionID.Runtime()}, nil
}

func (sessionIngressWrite) AuditTargets(v ingressfrontend.Ingress) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Write locks the session and then, through ingressclaim, the ingress gateway groups in the order
// of their ids.
func (w sessionIngressWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (ingressfrontend.Ingress, error) {
	var none ingressfrontend.Ingress
	locked, err := w.s.lockTarget(ctx, tx, w.in.SessionID.Runtime(), errcode.Create)
	if err != nil {
		return none, err
	}
	if err := locked.checkAddressable(errcode.Create); err != nil {
		return none, err
	}
	addresses := make([]ingressclaim.AppAddress, len(w.in.Frontends))
	for i, f := range w.in.Frontends {
		addresses[i] = ingressclaim.AppAddress{
			Group: f.GroupID.Runtime(), Subdomain: f.Subdomain, Port: f.Port,
			Enforcement: ingressclaim.PortEnforcement(f.Enforcement), Path: ingressfrontend.FrontendPath(i),
		}
	}
	frontend, err := w.s.claim.CreateAppIngress(ctx, tx, ingressclaim.AppIngressInput{
		Session: w.in.SessionID, AppName: w.in.AppName, Addresses: addresses, Path: "app_name",
	})
	if err != nil {
		return none, err
	}
	return w.s.ingressOfNewFrontend(ctx, tx, session.Type(), frontend)
}
