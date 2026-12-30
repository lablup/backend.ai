package deploymentstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressentity "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// publish sets the public setting, the route port and the address of each deployment of items
// from its ingress frontends, which are read with one statement.
func (s *Store) publish(ctx context.Context, tx pgx.Tx, op errcode.Operation, items []deployment.Deployment) error {
	ids := make([]uuid.UUID, len(items))
	for i, d := range items {
		ids[i] = d.ID.UUID()
	}
	frontends, err := s.addresses.Frontends(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, deployment.Type(), op)
	}
	for i := range items {
		of := frontends[items[i].ID.UUID()]
		publications := make([]ingressfrontend.Publication, len(of))
		for j, f := range of {
			publications[j] = ingressfrontend.Publication{
				ID: entity.NewFieldID[ingressentity.Kind](f.ID), Port: f.Port, Position: f.Position,
				Public: f.Public, Default: f.Default, Releasing: f.Releasing, URL: f.URL,
			}
		}
		address := ingressfrontend.PublicAddressOf(publications)
		items[i].OpenToPublic, items[i].RoutePort, items[i].URL = address.OpenToPublic, address.Port, address.URL
	}
	return nil
}

// published is publish of one deployment.
func (s *Store) published(ctx context.Context, tx pgx.Tx, op errcode.Operation, d deployment.Deployment) (deployment.Deployment, error) {
	items := []deployment.Deployment{d}
	if err := s.publish(ctx, tx, op, items); err != nil {
		return deployment.Deployment{}, err
	}
	return items[0], nil
}

// publishedRoute is the public setting and the chosen port of a deployment as it is read, which
// the writes start from. A deployment with no frontend is private with no chosen port.
func (s *Store) publishedRoute(ctx context.Context, tx pgx.Tx, op errcode.Operation, id entity.DeploymentID) (routeOf, error) {
	d, err := s.published(ctx, tx, op, deployment.Deployment{ID: id})
	if err != nil {
		return routeOf{}, err
	}
	return routeOf{dep: id, open: d.OpenToPublic, port: d.RoutePort}, nil
}
