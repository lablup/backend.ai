package sessionstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/session"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/session/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

// settleFrontends checks the ingress frontends of a create against the apps of the session and
// the groups its domain and project allow, before a row is written, and returns them in the
// order they are written. It locks the groups first, so that they stay allowed until the commit.
// The resource group is locked after them, unlike in ingressclaim, by the insert of the session.
func (s *Store) settleFrontends(ctx context.Context, tx pgx.Tx, in session.CreateInput, c created) ([]session.AppFrontend, error) {
	if len(in.IngressFrontends) == 0 {
		return nil, nil
	}
	out, err := session.PlanFrontends(c.apps(), in.IngressFrontends)
	if err != nil {
		return nil, err
	}
	groups := make([]entity.RuntimeID, len(out))
	for i, f := range out {
		groups[i] = f.GroupID.Runtime()
	}
	if err := s.claim.LockGroups(ctx, tx, groups); err != nil {
		return nil, err
	}
	// In the order of the list, so that a refusal names the first item of it.
	for i, f := range in.IngressFrontends {
		allowed, err := s.claim.Allowed(ctx, tx, ingressclaim.Use{
			Group: f.GroupID.Runtime(), Domain: c.domainID.UUID(), Project: c.projectID.UUID(),
		})
		if err != nil {
			return nil, err
		}
		if !allowed {
			return nil, session.FrontendNotAllowed(i)
		}
	}
	return out, nil
}

// writeFrontends makes the ingress frontends of the opened items and keeps the group of the
// others on their apps, under the locks of settleFrontends.
func (s *Store) writeFrontends(ctx context.Context, tx pgx.Tx, id entity.SessionID, frontends []session.AppFrontend) error {
	made := &ingressclaim.NewIngresses{}
	for _, f := range frontends {
		if !f.Open {
			group := f.GroupID
			err := s.q.SetSessionAppGroup(ctx, tx, sqlgen.SetSessionAppGroupParams{SessionID: id, Name: f.AppName, IngressGatewayGroupID: &group})
			if err != nil {
				return db.TranslateError(err, session.Type(), errcode.Create)
			}
			continue
		}
		_, err := s.claim.Create(ctx, tx, ingressclaim.Input{
			Target: id.Runtime(), AppName: &f.AppName, Group: f.GroupID.Runtime(), Protocol: ingressclaim.ProtocolHTTP,
			Subdomain: f.Subdomain, Port: f.Port, Enforcement: ingressclaim.PortEnforcement(f.Enforcement),
			Path: session.FrontendPath(f.Index), Made: made,
		})
		if err != nil {
			return err
		}
	}
	return nil
}
