package sessionstore

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/session/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

// appIngressPlan is what a start of an app does about the ingress of the app.
type appIngressPlan struct {
	// make reports that the start makes the ingress, which needs the CREATE of an ingress in
	// project.
	make    bool
	project entity.ProjectID
}

// planAppIngress plans the ingress of a start of the app. A start makes one for an HTTP app that
// has none, one being deleted included, of a session that is no replica of a deployment and was
// not created with an empty list of ingress frontends. A name too long for an ingress starts the
// app without one. A session or an app that is not there, and a session that takes no request
// (session.CheckAppRequest), make none: the write rejects them, so no CREATE is asked for them.
func (s *Store) planAppIngress(ctx context.Context, tx pgx.Tx, id entity.SessionID, name string) (appIngressPlan, error) {
	var none appIngressPlan
	// The database takes no NUL character, and no app has one.
	if strings.ContainsRune(name, 0) || ingressfrontend.CheckAppName(session.Type(), errcode.Update, name) != nil {
		return none, nil
	}
	row, found, err := db.Optional(s.q.GetSessionAppStart(ctx, tx, id))
	if err != nil {
		return none, db.TranslateError(err, session.Type(), errcode.Update)
	}
	if !found || row.IsReplica || !row.IngressOnAppStart {
		return none, nil
	}
	cur := session.Session{State: session.State(row.State), DesiredState: session.DesiredState(row.DesiredState)}
	if session.CheckAppRequest(cur) != nil {
		return none, nil
	}
	app, found, err := s.claim.SessionApp(ctx, tx, id, name)
	if err != nil {
		return none, err
	}
	if !found || app.Protocol != ingressclaim.ProtocolHTTP || app.Ingress != uuid.Nil {
		return none, nil
	}
	return appIngressPlan{make: true, project: row.ProjectID}, nil
}

// appIngressRead plans the ingress of a start before the write, to name what the gate decides.
// The write plans it again under the lock of the session.
type appIngressRead struct {
	s    *Store
	id   entity.SessionID
	name string
}

func (appIngressRead) Operation() rbac.Operation { return session.GetOperation().Operation }

func (appIngressRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r appIngressRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) (appIngressPlan, error) {
	return r.s.planAppIngress(ctx, tx, r.id, r.name)
}

// setAppIngresses sets on each request the ingress of its app.
func (s *Store) setAppIngresses(ctx context.Context, tx pgx.Tx, requests []session.AppRequest) error {
	if len(requests) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(requests))
	for _, r := range requests {
		ids = append(ids, r.SessionID.UUID())
	}
	rows, err := s.q.ListSessionAppIngresses(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, session.Type(), errcode.Read)
	}
	for i, r := range requests {
		j := slices.IndexFunc(rows, func(row sqlgen.ListSessionAppIngressesRow) bool {
			return row.SessionID == r.SessionID.UUID() && row.AppName == r.AppName
		})
		if j >= 0 {
			id := rows[j].IngressID
			requests[i].IngressID = &id
		}
	}
	return nil
}
