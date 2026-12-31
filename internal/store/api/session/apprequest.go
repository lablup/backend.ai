package sessionstore

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/session/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

// StartApp records a request to start an app of the main kernel of a running session, which the
// worker passes to the kernel. A pending request of the same kernel and app becomes superseded.
// The caller needs the UPDATE of the session. A session that is not running is a conflict, and a
// name that is not an app of the session or an input of a wrong form is InvalidInput.
//
// In the same transaction it makes the ingress of an HTTP app that has none, with a frontend in
// the group saved for the app or in the default authenticated one, pending and with no URL
// (planAppIngress). That start needs the CREATE of an ingress in the project too. An ingress
// refused, as for a group that is not allowed or with no default one, records no request.
func (s *Store) StartApp(ctx context.Context, id entity.SessionID, in session.StartAppInput) (session.AppRequest, error) {
	return s.writeAppRequest(ctx, appRequestWrite{s: s, id: id, op: session.StartAppOperation(), to: session.AppStart, in: in})
}

// StopApp records a request to stop an app. It records the request and rejects a session and a
// name as StartApp does; it needs the UPDATE of the session alone and makes no ingress.
func (s *Store) StopApp(ctx context.Context, id entity.SessionID, name string) (session.AppRequest, error) {
	return s.writeAppRequest(ctx, appRequestWrite{
		s: s, id: id, op: session.StopAppOperation(), to: session.AppStop, in: session.StartAppInput{Name: name},
	})
}

// writeAppRequest writes the request and, after the commit, wakes the routine of the worker,
// and that of the addresses when it made an ingress.
func (s *Store) writeAppRequest(ctx context.Context, w appRequestWrite) (session.AppRequest, error) {
	if w.to == session.AppStart {
		before, err := pipeline.ReadPublic(ctx, s.std.Pipeline, appIngressRead{s: s, id: w.id, name: w.in.Name})
		if err != nil {
			return session.AppRequest{}, err
		}
		w.before = before
	}
	out, err := pipeline.Write(ctx, s.std.Pipeline, w)
	if err != nil {
		return session.AppRequest{}, err
	}
	s.std.Wakeup.Notify(session.AppRequestKind{}.FieldType())
	if out.madeIngress {
		s.std.Wakeup.Notify(session.Type())
	}
	return out.request, nil
}

// appRequestWrite is the write of StartApp and StopApp.
type appRequestWrite struct {
	s  *Store
	id entity.SessionID
	op rbac.SingleOp
	to session.AppOperation
	in session.StartAppInput
	// before is the plan of the ingress of a start read before the write.
	before appIngressPlan
}

// appRequestWritten is what the write of a request made.
type appRequestWritten struct {
	request     session.AppRequest
	madeIngress bool
}

func (w appRequestWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: w.op, ID: w.id.Runtime()}
}

// References are the CREATE of an ingress in the project for a start that makes one.
func (w appRequestWrite) References() []rbac.Requirement {
	if !w.before.make {
		return nil
	}
	return []rbac.Requirement{rbac.ScopeRequirement{Op: session.CreateIngressOperation(), Scopes: []entity.RuntimeID{w.before.project.Runtime()}}}
}

func (appRequestWrite) AuditTargets(v appRequestWritten) []entity.RuntimeID {
	if !v.madeIngress || v.request.IngressID == nil {
		return nil
	}
	return []entity.RuntimeID{v.request.IngressID.Runtime()}
}

// Write locks the session, which serializes the requests of its apps, ends the pending request
// of the app, writes the new one and makes the ingress of a start that needs one.
func (w appRequestWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (appRequestWritten, error) {
	var none appRequestWritten
	wrap := func(err error) error { return db.TranslateError(err, session.Type(), errcode.Update) }
	locked, found, err := db.Optional(w.s.q.LockSession(ctx, tx, w.id))
	if err != nil {
		return none, wrap(err)
	}
	if !found {
		return none, errcode.NewEntity(session.Type(), errcode.Update, errcode.NotFound)
	}
	cur, err := toSession(sqlgen.GetSessionRow(locked))
	if err != nil {
		return none, err
	}
	if err := session.CheckAppRequest(cur); err != nil {
		return none, err
	}
	if err := w.in.Validate(kernelentrypoint.EnvNames()); err != nil {
		return none, err
	}
	apps, err := w.s.q.ListSessionApps(ctx, tx, []uuid.UUID{w.id.UUID()})
	if err != nil {
		return none, wrap(err)
	}
	if !slices.ContainsFunc(apps, func(a sqlgen.SessionApp) bool { return a.Name == w.in.Name }) {
		return none, session.UnknownApp()
	}
	var plan appIngressPlan
	if w.to == session.AppStart {
		if plan, err = w.s.planAppIngress(ctx, tx, w.id, w.in.Name); err != nil {
			return none, err
		}
		// The gate decided on what the read before the write found.
		if plan.make && !w.before.make {
			return none, errcode.NewEntity(session.Type(), errcode.Update, errcode.Conflict).WithMsg("the ingress of the app changed: try again")
		}
	}
	kernel, found, err := db.Optional(w.s.q.GetMainKernel(ctx, tx, w.id))
	if err != nil {
		return none, wrap(err)
	}
	if !found {
		return none, errcode.NewEntity(session.Type(), errcode.Update, errcode.Conflict).WithMsg("the session has no main kernel")
	}
	err = w.s.q.SupersedeSessionAppRequests(ctx, tx, sqlgen.SupersedeSessionAppRequestsParams{KernelID: entity.NewFieldID[entity.KernelKind](kernel), AppName: w.in.Name})
	if err != nil {
		return none, wrap(err)
	}
	request, err := w.insert(ctx, tx, entity.NewFieldID[entity.KernelKind](kernel))
	if err != nil {
		return none, err
	}
	if plan.make {
		if _, err := w.s.claim.CreateAppIngress(ctx, tx, ingressclaim.AppIngressInput{Session: w.id, AppName: w.in.Name, Path: "name"}); err != nil {
			return none, err
		}
	}
	requests := []session.AppRequest{request}
	if err := w.s.setAppIngresses(ctx, tx, requests); err != nil {
		return none, err
	}
	return appRequestWritten{request: requests[0], madeIngress: plan.make}, nil
}

func (w appRequestWrite) insert(ctx context.Context, tx pgx.Tx, kernel entity.KernelID) (session.AppRequest, error) {
	arguments := w.in.Arguments
	if arguments == nil {
		arguments = []session.AppArgument{}
	}
	environ := make(map[string]string, len(w.in.Environ))
	for _, e := range w.in.Environ {
		environ[e.Key] = e.Value
	}
	rawArguments, err := json.Marshal(arguments)
	if err != nil {
		return session.AppRequest{}, err
	}
	rawEnviron, err := json.Marshal(environ)
	if err != nil {
		return session.AppRequest{}, err
	}
	r, err := w.s.q.CreateSessionAppRequest(ctx, tx, sqlgen.CreateSessionAppRequestParams{
		SessionID: w.id, KernelID: kernel, AppName: w.in.Name, Operation: string(w.to), Arguments: rawArguments, Environ: rawEnviron,
	})
	if err != nil {
		return session.AppRequest{}, db.TranslateError(err, session.Type(), errcode.Update)
	}
	return toAppRequest(sqlgen.SessionAppRequest(r))
}

// toAppRequest converts a row. An error holds no value of the row.
func toAppRequest(r sqlgen.SessionAppRequest) (session.AppRequest, error) {
	out := session.AppRequest{
		ID: entity.NewFieldID[session.AppRequestKind](r.ID), SessionID: r.SessionID, KernelID: r.KernelID,
		AppName: r.AppName, Operation: session.AppOperation(r.Operation),
		Status: session.AppRequestStatus(r.Status), CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
	if err := json.Unmarshal(r.Arguments, &out.Arguments); err != nil {
		return session.AppRequest{}, fmt.Errorf("decode the arguments of the app request %s", out.ID)
	}
	if err := json.Unmarshal(r.Environ, &out.Environ); err != nil {
		return session.AppRequest{}, fmt.Errorf("decode the environment variables of the app request %s", out.ID)
	}
	if r.ErrorMessage.Valid {
		out.ErrorMessage = &r.ErrorMessage.String
	}
	return out, nil
}
