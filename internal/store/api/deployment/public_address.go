package deploymentstore

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressentity "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/ingressaddress"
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
		address := ingressfrontend.PublicAddressOf(publicationsOf(frontends[items[i].ID.UUID()]))
		items[i].OpenToPublic, items[i].RoutePort, items[i].URL = address.OpenToPublic, address.Port, address.URL
	}
	return nil
}

// publicationsOf are the frontends of a deployment as the rule of the public address reads them.
func publicationsOf(of []ingressaddress.Frontend) []ingressfrontend.Publication {
	out := make([]ingressfrontend.Publication, len(of))
	for i, f := range of {
		out[i] = ingressfrontend.Publication{
			ID: entity.NewFieldID[ingressentity.Kind](f.ID), Port: f.Port, Position: f.Position,
			Public: f.Public, PreviousPublic: f.PreviousPublic, Default: f.Default, Releasing: f.Releasing, URL: f.URL,
		}
	}
	return out
}

// published is publish of one deployment.
func (s *Store) published(ctx context.Context, tx pgx.Tx, op errcode.Operation, d deployment.Deployment) (deployment.Deployment, error) {
	items := []deployment.Deployment{d}
	if err := s.publish(ctx, tx, op, items); err != nil {
		return deployment.Deployment{}, err
	}
	return items[0], nil
}

// publishedRoute is the public setting and the chosen port the writes start from: whether a
// frontend is in a public group now, so that an open previous address does not count, and the
// port a deployment is read with. A deployment with no frontend is private with no chosen port.
func (s *Store) publishedRoute(ctx context.Context, tx pgx.Tx, op errcode.Operation, id entity.DeploymentID) (routeOf, error) {
	of, err := s.publicationsByID(ctx, tx, op, id)
	if err != nil {
		return routeOf{}, err
	}
	return routeOfPublications(id, of), nil
}

// activationRoute is publishedRoute as an activation judges it: a releasing frontend does not
// open the deployment.
func (s *Store) activationRoute(ctx context.Context, tx pgx.Tx, op errcode.Operation, id entity.DeploymentID) (routeOf, error) {
	of, err := s.publicationsByID(ctx, tx, op, id)
	if err != nil {
		return routeOf{}, err
	}
	live := slices.DeleteFunc(of, func(p ingressfrontend.Publication) bool { return p.Releasing })
	return routeOfPublications(id, live), nil
}

func (s *Store) publicationsByID(ctx context.Context, tx pgx.Tx, op errcode.Operation, id entity.DeploymentID) ([]ingressfrontend.Publication, error) {
	frontends, err := s.addresses.Frontends(ctx, tx, []uuid.UUID{id.UUID()})
	if err != nil {
		return nil, db.TranslateError(err, deployment.Type(), op)
	}
	return publicationsOf(frontends[id.UUID()]), nil
}

func routeOfPublications(id entity.DeploymentID, of []ingressfrontend.Publication) routeOf {
	return routeOf{dep: id, open: ingressfrontend.InPublicGroup(of), port: ingressfrontend.PublicAddressOf(of).Port}
}
