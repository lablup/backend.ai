package usagebucketstore

import (
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/usagebucket"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/usagebucket/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Positions *writepos.Recorder
}

// Store runs the reads of the usage buckets of one kind. Build it with New.
type Store struct {
	kind     usagebucket.Kind
	cols     columns
	env      pipeline.Env
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[usagebucket.Bucket]
	order    search.OrderMap[usagebucket.OrderField]
}

// columns are the tables and the columns of one kind.
type columns struct {
	table, slots schema.Table
	id           schema.Col[uuid.UUID]
	resourceGrp  schema.Col[entity.ResourceGroupID]
	domain       schema.Col[entity.DomainID]
	project      *schema.Col[entity.ProjectID]
	user         *schema.Col[entity.UserID]
	start, end   schema.Col[time.Time]
	created      schema.Col[time.Time]
	updated      schema.Col[time.Time]
	// target is the column the aggregate groups by as the target of the kind.
	target schema.AnyCol
	// slotsBucket, slotsType and slotsUsage are the columns of the slot table.
	slotsBucket, slotsType, slotsUsage schema.AnyCol
}

func columnsOf(k usagebucket.Kind) columns {
	switch k {
	case usagebucket.KindProject:
		project, rg := schema.ProjectUsageBucketsProjectID, schema.ProjectUsageBucketsResourceGroupID
		return columns{
			table: schema.ProjectUsageBuckets, slots: schema.ProjectUsageBucketSlots,
			id: schema.ProjectUsageBucketsID, resourceGrp: rg, domain: schema.ProjectUsageBucketsDomainID,
			project: &project, start: schema.ProjectUsageBucketsPeriodStart, end: schema.ProjectUsageBucketsPeriodEnd,
			created: schema.ProjectUsageBucketsCreatedAt, updated: schema.ProjectUsageBucketsUpdatedAt,
			target:      project,
			slotsBucket: schema.ProjectUsageBucketSlotsUsageBucketID, slotsType: schema.ProjectUsageBucketSlotsResourceSlotTypeID,
			slotsUsage: schema.ProjectUsageBucketSlotsResourceUsage,
		}
	case usagebucket.KindUser:
		project, user := schema.UserUsageBucketsProjectID, schema.UserUsageBucketsUserID
		return columns{
			table: schema.UserUsageBuckets, slots: schema.UserUsageBucketSlots,
			id: schema.UserUsageBucketsID, resourceGrp: schema.UserUsageBucketsResourceGroupID, domain: schema.UserUsageBucketsDomainID,
			project: &project, user: &user, start: schema.UserUsageBucketsPeriodStart, end: schema.UserUsageBucketsPeriodEnd,
			created: schema.UserUsageBucketsCreatedAt, updated: schema.UserUsageBucketsUpdatedAt,
			target:      user,
			slotsBucket: schema.UserUsageBucketSlotsUsageBucketID, slotsType: schema.UserUsageBucketSlotsResourceSlotTypeID,
			slotsUsage: schema.UserUsageBucketSlotsResourceUsage,
		}
	case usagebucket.KindDomain:
	}
	return columns{
		table: schema.DomainUsageBuckets, slots: schema.DomainUsageBucketSlots,
		id: schema.DomainUsageBucketsID, resourceGrp: schema.DomainUsageBucketsResourceGroupID, domain: schema.DomainUsageBucketsDomainID,
		start: schema.DomainUsageBucketsPeriodStart, end: schema.DomainUsageBucketsPeriodEnd,
		created: schema.DomainUsageBucketsCreatedAt, updated: schema.DomainUsageBucketsUpdatedAt,
		target:      schema.DomainUsageBucketsDomainID,
		slotsBucket: schema.DomainUsageBucketSlotsUsageBucketID, slotsType: schema.DomainUsageBucketSlotsResourceSlotTypeID,
		slotsUsage: schema.DomainUsageBucketSlotsResourceUsage,
	}
}

// New returns the Store of the kind. It builds the search spec and the searcher of its table.
func New(kind usagebucket.Kind, d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("usage bucket store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("usage bucket store: Gate is required")
	case d.Positions == nil:
		return nil, errors.New("usage bucket store: Positions is required")
	}
	cols := columnsOf(kind)
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     cols.table,
		Entity:    kind.Type(),
		ID:        cols.id,
		CreatedAt: cols.created,
		Scopes:    map[entity.Type]schema.AnyCol{entity.ResourceGroupKind{}.Type(): cols.resourceGrp},
	})
	if err != nil {
		return nil, err
	}
	s := &Store{
		kind: kind,
		cols: cols,
		// A read records no audit entry, so the env has no recorder.
		env:  pipeline.Env{Pools: d.Pools, Gate: d.Gate, Positions: d.Positions},
		q:    sqlgen.New(),
		spec: spec,
		order: search.OrderMap[usagebucket.OrderField]{
			usagebucket.OrderPeriodStart: search.Col(cols.start),
			usagebucket.OrderCreatedAt:   search.Col(cols.created),
		},
	}
	s.searcher = search.New(spec, scanner{s: s})
	return s, nil
}
