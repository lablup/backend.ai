package ingressaddress

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/store/common/ingressaddress/internal/sqlgen"
)

// Frontend is an ingress frontend of a deployment and its backend.
type Frontend struct {
	ID uuid.UUID
	// IngressID is the ingress of the frontend.
	IngressID uuid.UUID
	// Port is the port of the backend, nil when it names none.
	Port *int32
	// Position is the place of Port in the ports of the revision, nil for a port it has not.
	Position *int32
	Public   bool
	// PreviousPublic reports a previous address of a public group that is still open: the
	// frontend has a URL.
	PreviousPublic bool
	Default        bool
	Releasing      bool
	// URL is nil when the worker wrote none.
	URL *string
}

// Reader reads the ingress frontends of deployments.
type Reader struct {
	q *sqlgen.Queries
}

// New returns a Reader.
func New() *Reader { return &Reader{q: sqlgen.New()} }

// Frontends returns the frontends of each deployment of ids, read with one statement. A
// deployment with none is not in the map.
func (r *Reader) Frontends(ctx context.Context, db sqlgen.DBTX, ids []uuid.UUID) (map[uuid.UUID][]Frontend, error) {
	rows, err := r.q.ListDeploymentFrontends(ctx, db, ids)
	if err != nil {
		return nil, fmt.Errorf("read the ingress frontends of the deployments: %w", err)
	}
	out := map[uuid.UUID][]Frontend{}
	for _, row := range rows {
		f := Frontend{ID: row.ID, IngressID: row.IngressID, Port: int4(row.Port), Position: int4(row.Position), Public: row.Public,
			Default: row.IsDefault, Releasing: row.Releasing,
			PreviousPublic: row.PreviousPublic}
		if row.Url.Valid {
			f.URL = &row.Url.String
		}
		out[row.DeploymentID] = append(out[row.DeploymentID], f)
	}
	return out, nil
}

func int4(v pgtype.Int4) *int32 {
	if !v.Valid {
		return nil
	}
	return &v.Int32
}
