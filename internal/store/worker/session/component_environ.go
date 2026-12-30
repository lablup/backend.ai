package workersession

import (
	"context"
	"fmt"
	"log/slog"
	"maps"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/session/internal/sqlgen"
)

// addComponentEnviron adds to the kernels of the replicas of a component of a deployment group
// the access token of each component it depends on and the URL of the ingress of that token,
// which the worker made on the ingress of the public address at that time. A dependency with no
// token, or whose ingress has no URL, gives neither. The values are in the answer
// only: no row, log or error holds a token. A kernel whose token cannot be decrypted is left
// out.
func (s *Store) addComponentEnviron(ctx context.Context, db sqlgen.DBTX, requests []session.KernelRequest) ([]session.KernelRequest, error) {
	var ids []uuid.UUID
	for _, r := range requests {
		if r.DeploymentID != nil {
			ids = append(ids, r.DeploymentID.UUID())
		}
	}
	if len(ids) == 0 {
		return requests, nil
	}
	rows, err := s.q.ComponentEnviron(ctx, db, ids)
	if err != nil {
		return nil, fmt.Errorf("read the environment of the components: %w", err)
	}
	targets := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		targets[i] = r.TargetDeploymentID.UUID()
	}
	urls, err := s.ingressURLs(ctx, db, targets)
	if err != nil {
		return nil, err
	}
	environ := map[entity.DeploymentID]map[string]string{}
	broken := map[entity.DeploymentID]bool{}
	for _, r := range rows {
		url, ok := urls[r.IngressID.UUID()]
		if !ok {
			continue
		}
		token, err := s.token.DecryptFor(ctx, r.DependencyID, r.Token)
		if err != nil {
			slog.ErrorContext(ctx, "access token of a component cannot be decrypted", "dependency_id", r.DependencyID, "error", err)
			broken[r.DeploymentID] = true
			continue
		}
		if environ[r.DeploymentID] == nil {
			environ[r.DeploymentID] = map[string]string{}
		}
		urlName, tokenName := deployment.ComponentEnvironNames(r.Name)
		environ[r.DeploymentID][urlName], environ[r.DeploymentID][tokenName] = url, token
	}
	out := requests[:0]
	for _, r := range requests {
		if r.DeploymentID != nil {
			if broken[*r.DeploymentID] {
				continue
			}
			if add := environ[*r.DeploymentID]; add != nil {
				if r.Environ == nil {
					r.Environ = map[string]string{}
				}
				maps.Copy(r.Environ, add)
			}
		}
		out = append(out, r)
	}
	return out, nil
}
