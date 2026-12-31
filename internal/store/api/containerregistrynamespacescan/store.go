package scanstore

import (
	"errors"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/containerregistrynamespacescan/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pipeline pipeline.Env
	History  *history.Writer
	// Wakeup is told after the commit of a request that the Machine has to act on.
	Wakeup standard.Waker
}

// Store runs the operations of the scans. Build it with New.
type Store struct {
	env      pipeline.Env
	history  *history.Writer
	wake     standard.Waker
	q        *sqlgen.Queries
	searcher *search.Searcher[registrynamespace.Scan]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pipeline.Pools == nil:
		return nil, errors.New("container registry namespace scan store: Pools is required")
	case d.Pipeline.Gate == nil:
		return nil, errors.New("container registry namespace scan store: Gate is required")
	case d.Pipeline.Audit == nil:
		return nil, errors.New("container registry namespace scan store: Audit is required")
	case d.History == nil:
		return nil, errors.New("container registry namespace scan store: History is required")
	case d.Pipeline.Positions == nil:
		return nil, errors.New("container registry namespace scan store: Positions is required")
	case d.Wakeup == nil:
		return nil, errors.New("container registry namespace scan store: Wakeup is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.ContainerRegistryNamespaceScans,
		Entity:    registrynamespace.ScanType(),
		ID:        schema.ContainerRegistryNamespaceScansID,
		CreatedAt: schema.ContainerRegistryNamespaceScansCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	return &Store{
		env:      d.Pipeline,
		history:  d.History,
		wake:     d.Wakeup,
		q:        sqlgen.New(),
		searcher: search.New(spec, scanScanner{}),
	}, nil
}

// scanColumns are the columns scanScanner reads, in order.
func scanColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.ContainerRegistryNamespaceScansID, schema.ContainerRegistryNamespaceScansNamespaceID,
		schema.ContainerRegistryNamespaceScansReference, schema.ContainerRegistryNamespaceScansScannedCount,
		schema.ContainerRegistryNamespaceScansSkippedCount, schema.ContainerRegistryNamespaceScansFailedCount,
		schema.ContainerRegistryNamespaceScansDesiredState, schema.ContainerRegistryNamespaceScansState,
		schema.ContainerRegistryNamespaceScansCreatedAt, schema.ContainerRegistryNamespaceScansUpdatedAt,
	}
}

// scanScanner reads a row of container_registry_namespace_scans.
type scanScanner struct{}

func (scanScanner) Scan(r search.Row) (registrynamespace.Scan, error) {
	var (
		v                         registrynamespace.Scan
		id                        uuid.UUID
		desired                   *string
		state                     string
		scanned, skipped, failedN int32
	)
	if err := r.Scan(&id, &v.NamespaceID, &v.Reference, &scanned, &skipped, &failedN, &desired, &state, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return registrynamespace.Scan{}, err
	}
	v.ID = entity.NewFieldID[entity.ContainerRegistryNamespaceScanKind](id)
	v.ScannedCount, v.SkippedCount, v.FailedCount = int(scanned), int(skipped), int(failedN)
	if desired != nil {
		v.DesiredState = registrynamespace.ScanDesiredState(*desired)
	}
	v.State = registrynamespace.ScanState(state)
	return v, nil
}
