package workerdeploymentgroup

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressentity "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deploymentgroup/internal/sqlgen"
)

// publicURLs returns the public URL of each deployment of ids that has one, the url the API
// shows (ingressfrontend.PublicAddressOf). The readiness of a dependency
// (store/worker/deploymentgroup) and the environment of its dependents (store/worker/session)
// follow the same rule: keep the two the same.
func (s *Store) publicURLs(ctx context.Context, db sqlgen.DBTX, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	out := map[uuid.UUID]string{}
	if len(ids) == 0 {
		return out, nil
	}
	frontends, err := s.addresses.Frontends(ctx, db, ids)
	if err != nil {
		return nil, fmt.Errorf("read the addresses of the dependencies: %w", err)
	}
	for id, of := range frontends {
		publications := make([]ingressfrontend.Publication, len(of))
		for i, f := range of {
			publications[i] = ingressfrontend.Publication{
				ID: entity.NewFieldID[ingressentity.Kind](f.ID), Port: f.Port, Position: f.Position,
				Public: f.Public, Default: f.Default, Releasing: f.Releasing, URL: f.URL,
			}
		}
		if url := ingressfrontend.PublicAddressOf(publications).URL; url != nil && *url != "" {
			out[id] = *url
		}
	}
	return out, nil
}
