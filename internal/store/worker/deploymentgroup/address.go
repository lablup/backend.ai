package workerdeploymentgroup

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressentity "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/store/common/ingressaddress"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deploymentgroup/internal/sqlgen"
)

// publicURLs returns the public URL of each deployment of ids that has one, the url the API
// shows (ingressfrontend.PublicAddressOf). A dependency is addressed by it, and the token of a
// dependent is made on the ingress of that address; the environment of the dependent takes the
// URL of the ingress of the token (store/worker/session).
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
		if url := ingressfrontend.PublicAddressOf(publications(of)).URL; url != nil && *url != "" {
			out[id] = *url
		}
	}
	return out, nil
}

// publications are the frontends of a deployment as the rule of the public address reads them.
func publications(of []ingressaddress.Frontend) []ingressfrontend.Publication {
	out := make([]ingressfrontend.Publication, len(of))
	for i, f := range of {
		out[i] = ingressfrontend.Publication{
			ID: entity.NewFieldID[ingressentity.Kind](f.ID), Port: f.Port, Position: f.Position,
			Public: f.Public, Default: f.Default, Releasing: f.Releasing, URL: f.URL,
		}
	}
	return out
}
