package workersession

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressentity "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/store/common/ingressaddress"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/session/internal/sqlgen"
)

// ingressURLs returns the URL of each ingress of the deployments of ids that has one. Of the
// frontends of one ingress it is that of the rule of the public address
// (ingressfrontend.PublicAddressOf): the authenticated group first, never a releasing one.
func ingressURLs(ctx context.Context, db sqlgen.DBTX, addresses *ingressaddress.Reader, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	out := map[uuid.UUID]string{}
	if len(ids) == 0 {
		return out, nil
	}
	frontends, err := addresses.Frontends(ctx, db, ids)
	if err != nil {
		return nil, fmt.Errorf("read the addresses of the dependencies: %w", err)
	}
	ingresses := map[uuid.UUID][]ingressfrontend.Publication{}
	for _, of := range frontends {
		for _, f := range of {
			ingresses[f.IngressID] = append(ingresses[f.IngressID], ingressfrontend.Publication{
				ID: entity.NewFieldID[ingressentity.Kind](f.ID), Port: f.Port, Position: f.Position,
				Public: f.Public, Default: f.Default, Releasing: f.Releasing, URL: f.URL,
			})
		}
	}
	for id, publications := range ingresses {
		if url := ingressfrontend.PublicAddressOf(publications).URL; url != nil && *url != "" {
			out[id] = *url
		}
	}
	return out, nil
}
