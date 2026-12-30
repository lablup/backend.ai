package ingressgroupstore

import (
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/ingressgroup/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/ingressuse"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Graph     *graph.Writer
	Positions *writepos.Recorder
}

// Store runs the operations of the ingress group. Build it with New.
type Store struct {
	std    standard.Env
	rows   groupRows
	graph  *graph.Writer
	global entity.RuntimeID
	q      *sqlgen.Queries
	uses   *ingressuse.Writer
}

// New returns the Store. It builds the sqlc queries.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("ingress group store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("ingress group store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("ingress group store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("ingress group store: Graph is required")
	case d.Positions == nil:
		return nil, errors.New("ingress group store: Positions is required")
	}
	s := &Store{
		std:    standard.Env{Pipeline: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}, Graph: d.Graph},
		graph:  d.Graph,
		global: d.Gate.GlobalID(),
		q:      sqlgen.New(),
		uses:   ingressuse.New(),
	}
	s.rows = groupRows{s: s}
	return s, nil
}
