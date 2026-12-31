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

// AddressSource is what a frontend is written from, as far as the frontend says it, and its state.
// PreviousSubdomain is empty with no previous address to keep open.
type AddressSource = sqlgen.AddressSourceRow

// Reader reads the ingress frontends of deployments, and what the frontend of a deployment or a
// session is written from.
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

// AddressSource reads what the frontend is written from. ok is false for a
// frontend that is gone or releasing.
func (r *Reader) AddressSource(ctx context.Context, db sqlgen.DBTX, frontend uuid.UUID) (AddressSource, bool, error) {
	rows, err := r.q.AddressSource(ctx, db, frontend)
	if err != nil {
		return AddressSource{}, false, fmt.Errorf("read the frontend: %w", err)
	}
	if len(rows) == 0 {
		return AddressSource{}, false, nil
	}
	return rows[0], true, nil
}

func int4(v pgtype.Int4) *int32 {
	if !v.Valid {
		return nil
	}
	return &v.Int32
}
