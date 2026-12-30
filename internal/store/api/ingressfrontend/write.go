package ingressfrontendstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

// CreateFrontend makes a frontend of a deployment with the UPDATE of it, pending and with no
// URL. A group the domain and the project of the deployment do not both allow and a port the
// active revisions do not have are invalid input. A terminating deployment, a name or a strict
// port in use and a second frontend of the port in the group are a conflict.
func (s *Store) CreateFrontend(ctx context.Context, in ingressfrontend.CreateInput) (ingressfrontend.FrontendInfo, error) {
	return pipeline.Write(ctx, s.env, createWrite{s: s, in: in})
}

type createWrite struct {
	s  *Store
	in ingressfrontend.CreateInput
}

func (w createWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: ingressfrontend.CreateOperation(), ID: w.in.DeploymentID.Runtime()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (ingressfrontend.FrontendInfo, error) {
	if err := w.checkDeployment(ctx, tx); err != nil {
		return ingressfrontend.FrontendInfo{}, err
	}
	id, err := w.s.claim.Create(ctx, tx, ingressclaim.Input{
		Target: w.in.DeploymentID.Runtime(), TargetPort: &w.in.TargetPort, Group: w.in.GroupID.Runtime(),
		Protocol: ingressclaim.ProtocolHTTP, Subdomain: w.in.Subdomain, Port: w.in.Port,
		Enforcement: ingressclaim.PortEnforcement(w.in.Enforcement),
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

// checkDeployment locks the deployment and checks that it can take a frontend of the port.
func (w createWrite) checkDeployment(ctx context.Context, tx pgx.Tx) error {
	typ, op := deployment.Type(), errcode.Create
	cur, err := w.s.q.LockDeploymentOfFrontend(ctx, tx, w.in.DeploymentID)
	if err != nil {
		return db.TranslateError(err, typ, op)
	}
	if err := deployment.CheckUpdatable(deployment.DesiredState(cur.DesiredState)); err != nil {
		return err
	}
	// The claim checks the range of the port, which an int32 holds.
	if err := ingressfrontend.CheckTargetPort(typ, op, w.in.TargetPort); err != nil {
		return err
	}
	serving, err := w.s.revisionPorts(ctx, tx, []uuid.NullUUID{cur.CurrentRevisionID, cur.TargetRevisionID})
	if err != nil {
		return err
	}
	return deployment.CheckFrontendPort(op, int32(w.in.TargetPort), serving)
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
