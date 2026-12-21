package storagevolumestore

import (
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/storagevolume"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/storagevolume/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	History   *history.Writer
	Graph     *graph.Writer
	Positions *writepos.Recorder
}

// Store runs the operations of the storage volume. Build it with New.
type Store struct {
	std      standard.Env
	graph    *graph.Writer
	rows     volumeRows
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[storagevolume.Volume]
	orders   search.OrderMap[storagevolume.OrderField]
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("storage volume store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("storage volume store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("storage volume store: Audit is required")
	case d.History == nil:
		return nil, errors.New("storage volume store: History is required")
	case d.Graph == nil:
		return nil, errors.New("storage volume store: Graph is required")
	case d.Positions == nil:
		return nil, errors.New("storage volume store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.StorageVolumes,
		Entity:    storagevolume.Type(),
		ID:        schema.StorageVolumesID,
		CreatedAt: schema.StorageVolumesCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	s := &Store{
		std:      standard.Env{Pipeline: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}, History: d.History, Graph: d.Graph},
		graph:    d.Graph,
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, volumeScanner{}),
		orders: search.OrderMap[storagevolume.OrderField]{
			storagevolume.OrderCreatedAt: search.Col(schema.StorageVolumesCreatedAt),
			storagevolume.OrderUpdatedAt: search.Col(schema.StorageVolumesUpdatedAt),
			storagevolume.OrderName:      search.Col(schema.StorageVolumesName),
			storagevolume.OrderDeletedAt: search.NullableCol(schema.StorageVolumesDeletedAt),
		},
	}
	s.rows = volumeRows{s: s}
	return s, nil
}

// volumeColumns are the columns volumeScanner reads, in order.
func volumeColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.StorageVolumesID, schema.StorageVolumesName, schema.StorageVolumesStorageBackendID,
		schema.StorageVolumesStorageGroupID, schema.StorageVolumesStatusStaleAfter, schema.StorageVolumesUsageExposure,
		schema.StorageVolumesState, schema.StorageVolumesDeletedAt, schema.StorageVolumesCreatedAt, schema.StorageVolumesUpdatedAt,
	}
}

// volumeScanner reads a row of storage_volumes.
type volumeScanner struct{}

func (volumeScanner) Scan(r search.Row) (storagevolume.Volume, error) {
	var (
		v       storagevolume.Volume
		stale   pgtype.Interval
		usage   []string
		state   string
		deleted pgtype.Timestamptz
	)
	if err := r.Scan(&v.ID, &v.Name, &v.StorageBackendID, &v.StorageGroupID, &stale, &usage, &state, &deleted, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return storagevolume.Volume{}, err
	}
	v.StatusStaleAfter = durationOf(stale)
	v.UsageExposure = usageOf(usage)
	v.State = lifecycle.State(state)
	v.DeletedAt = timeOf(deleted)
	return v, nil
}

func toVolume(r sqlgen.GetStorageVolumeRow) storagevolume.Volume {
	return storagevolume.Volume{
		ID:               r.ID,
		Name:             r.Name,
		StorageBackendID: r.StorageBackendID,
		StorageGroupID:   r.StorageGroupID,
		StatusStaleAfter: durationOf(r.StatusStaleAfter),
		UsageExposure:    usageOf(r.UsageExposure),
		State:            lifecycle.State(r.State),
		DeletedAt:        timeOf(r.DeletedAt),
		CreatedAt:        r.CreatedAt.Time,
		UpdatedAt:        r.UpdatedAt.Time,
	}
}

const (
	hoursPerDay  = 24
	daysPerMonth = 30
)

// durationOf converts an interval: a month counts as 30 days.
func durationOf(iv pgtype.Interval) time.Duration {
	days := int64(iv.Days) + int64(iv.Months)*daysPerMonth
	return time.Duration(iv.Microseconds)*time.Microsecond + time.Duration(days)*hoursPerDay*time.Hour
}

func timeOf(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

func usageOf(in []string) []storagevolume.UsageField {
	out := make([]storagevolume.UsageField, len(in))
	for i, s := range in {
		out[i] = storagevolume.UsageField(s)
	}
	return out
}

func usageStrings(in []storagevolume.UsageField) []string {
	out := make([]string, len(in))
	for i, f := range in {
		out[i] = string(f)
	}
	return out
}
