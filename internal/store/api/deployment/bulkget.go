package deploymentstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deployment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// bulkGet is the partial bulk get of the rows of a deployment by id. The gate is the READ of
// the deployment of each row, which owners reads in the transaction; the rows of the items
// that pass are read in one statement.
type bulkGet[K comparable, T any] struct {
	op     rbac.BulkOp
	ids    []K
	owners func(ctx context.Context, tx pgx.Tx, items []K) ([]entity.RuntimeID, error)
	load   func(ctx context.Context, tx pgx.Tx, ids []K) (map[K]T, error)
	got    map[K]T
	loaded bool
}

func (b *bulkGet[K, T]) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: b.op, Kind: rbac.BulkFieldOwners}
}

func (*bulkGet[K, T]) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (b *bulkGet[K, T]) Items() []K { return b.ids }

func (*bulkGet[K, T]) Targets(K) []entity.RuntimeID { return nil }

func (b *bulkGet[K, T]) FieldOwners(ctx context.Context, tx pgx.Tx, items []K) ([]entity.RuntimeID, error) {
	return b.owners(ctx, tx, items)
}

func (b *bulkGet[K, T]) Read(ctx context.Context, tx pgx.Tx, id K) (T, error) {
	var zero T
	if !b.loaded {
		got, err := b.load(ctx, tx, b.ids)
		if err != nil {
			return zero, err
		}
		b.got, b.loaded = got, true
	}
	v, ok := b.got[id]
	if !ok {
		return zero, deployment.NotFound(errcode.Read)
	}
	return v, nil
}

// ownersBy returns the deployment of each id in item order, the zero id for a row that does
// not exist.
func ownersBy[K comparable](items []K, uuidOf func(K) uuid.UUID, rows map[uuid.UUID]entity.DeploymentID) []entity.RuntimeID {
	out := make([]entity.RuntimeID, len(items))
	for i, it := range items {
		if d, ok := rows[uuidOf(it)]; ok {
			out[i] = d.Runtime()
		}
	}
	return out
}

func uuidsOf[K comparable](items []K, uuidOf func(K) uuid.UUID) []uuid.UUID {
	out := make([]uuid.UUID, len(items))
	for i, it := range items {
		out[i] = uuidOf(it)
	}
	return out
}

// byID is the read of the rows of a table by the id column: the search of the rows, the id
// column and the columns the scanner reads, and the conversions between the id and its uuid.
type byID[K comparable, T any] struct {
	rows   searchOf[T]
	col    schema.Col[uuid.UUID]
	cols   []schema.AnyCol
	uuidOf func(K) uuid.UUID
	keyOf  func(T) K
}

// load reads the rows of a table whose id column is in ids, in one statement, and keys
// them by their id.
func (l byID[K, T]) load(ctx context.Context, tx pgx.Tx, ids []K) (map[K]T, error) {
	n := len(ids)
	q := search.Query{
		Where:   uuidFilterCond(l.col, query.UUIDFilter{In: uuidsOf(ids, l.uuidOf)}, plainUUID, false),
		Page:    query.Page{Limit: &n},
		Columns: l.cols,
		Skip:    query.Skip{Total: true},
	}
	res, err := l.rows.global(q)(ctx, tx)
	if err != nil {
		return nil, err
	}
	out := make(map[K]T, len(res.Items))
	for _, it := range res.Items {
		out[l.keyOf(it)] = it
	}
	return out, nil
}

// BulkGetRevision reads each revision of ids with the READ of its deployment. A revision the
// caller may not read or that does not exist is in Failed.
func (s *Store) BulkGetRevision(ctx context.Context, ids []deployment.RevisionID) (query.Partial[deployment.RevisionID, deployment.Revision], error) {
	uuidOf := func(id deployment.RevisionID) uuid.UUID { return id.UUID() }
	return pipeline.ReadBulk(ctx, s.std.Pipeline, &bulkGet[deployment.RevisionID, deployment.Revision]{
		op: deployment.BulkGetRevisionOperation(), ids: ids,
		owners: func(ctx context.Context, tx pgx.Tx, items []deployment.RevisionID) ([]entity.RuntimeID, error) {
			rows, err := s.q.RevisionOwners(ctx, tx, uuidsOf(items, uuidOf))
			if err != nil {
				return nil, db.TranslateError(err, deployment.Type(), errcode.Read)
			}
			m := make(map[uuid.UUID]entity.DeploymentID, len(rows))
			for _, r := range rows {
				m[r.ID] = r.DeploymentID
			}
			return ownersBy(items, uuidOf, m), nil
		},
		load: func(ctx context.Context, tx pgx.Tx, ids []deployment.RevisionID) (map[deployment.RevisionID]deployment.Revision, error) {
			return byID[deployment.RevisionID, deployment.Revision]{rows: s.revisionSearch, col: schema.DeploymentRevisionsID, cols: revisionColumns(), uuidOf: uuidOf, keyOf: func(v deployment.Revision) deployment.RevisionID { return v.ID }}.load(ctx, tx, ids)
		},
	})
}

// BulkGetGroup reads each replica group of ids with the READ of its deployment.
func (s *Store) BulkGetGroup(ctx context.Context, ids []deployment.ReplicaGroupID) (query.Partial[deployment.ReplicaGroupID, deployment.Group], error) {
	uuidOf := func(id deployment.ReplicaGroupID) uuid.UUID { return id.UUID() }
	return pipeline.ReadBulk(ctx, s.std.Pipeline, &bulkGet[deployment.ReplicaGroupID, deployment.Group]{
		op: deployment.BulkGetGroupOperation(), ids: ids,
		owners: func(ctx context.Context, tx pgx.Tx, items []deployment.ReplicaGroupID) ([]entity.RuntimeID, error) {
			rows, err := s.q.ReplicaGroupOwners(ctx, tx, uuidsOf(items, uuidOf))
			if err != nil {
				return nil, db.TranslateError(err, deployment.Type(), errcode.Read)
			}
			m := make(map[uuid.UUID]entity.DeploymentID, len(rows))
			for _, r := range rows {
				m[r.ID] = r.DeploymentID
			}
			return ownersBy(items, uuidOf, m), nil
		},
		load: func(ctx context.Context, tx pgx.Tx, ids []deployment.ReplicaGroupID) (map[deployment.ReplicaGroupID]deployment.Group, error) {
			return byID[deployment.ReplicaGroupID, deployment.Group]{rows: s.groupSearch, col: schema.ReplicaGroupsID, cols: groupColumns(), uuidOf: uuidOf, keyOf: func(v deployment.Group) deployment.ReplicaGroupID { return v.ID }}.load(ctx, tx, ids)
		},
	})
}

// BulkGetReplica reads each replica of ids with the READ of its deployment.
func (s *Store) BulkGetReplica(ctx context.Context, ids []deployment.ReplicaID) (query.Partial[deployment.ReplicaID, deployment.Replica], error) {
	uuidOf := func(id deployment.ReplicaID) uuid.UUID { return id.UUID() }
	return pipeline.ReadBulk(ctx, s.std.Pipeline, &bulkGet[deployment.ReplicaID, deployment.Replica]{
		op: deployment.BulkGetReplicaOperation(), ids: ids,
		owners: func(ctx context.Context, tx pgx.Tx, items []deployment.ReplicaID) ([]entity.RuntimeID, error) {
			rows, err := s.q.ReplicaOwners(ctx, tx, uuidsOf(items, uuidOf))
			if err != nil {
				return nil, db.TranslateError(err, deployment.Type(), errcode.Read)
			}
			m := make(map[uuid.UUID]entity.DeploymentID, len(rows))
			for _, r := range rows {
				m[r.ID] = r.DeploymentID
			}
			return ownersBy(items, uuidOf, m), nil
		},
		load: func(ctx context.Context, tx pgx.Tx, ids []deployment.ReplicaID) (map[deployment.ReplicaID]deployment.Replica, error) {
			return byID[deployment.ReplicaID, deployment.Replica]{rows: s.replicaSearch, col: schema.ReplicasID, cols: replicaColumns(), uuidOf: uuidOf, keyOf: func(v deployment.Replica) deployment.ReplicaID { return v.ID }}.load(ctx, tx, ids)
		},
	})
}

// BulkGetToken reads each access token of ids with the READ of its deployment.
func (s *Store) BulkGetToken(ctx context.Context, ids []deployment.AccessTokenID) (query.Partial[deployment.AccessTokenID, deployment.AccessToken], error) {
	uuidOf := func(id deployment.AccessTokenID) uuid.UUID { return id.UUID() }
	return pipeline.ReadBulk(ctx, s.std.Pipeline, &bulkGet[deployment.AccessTokenID, deployment.AccessToken]{
		op: deployment.BulkGetTokenOperation(), ids: ids,
		owners: func(ctx context.Context, tx pgx.Tx, items []deployment.AccessTokenID) ([]entity.RuntimeID, error) {
			return s.tokenOwners(ctx, tx, items, errcode.Read)
		},
		load: func(ctx context.Context, tx pgx.Tx, ids []deployment.AccessTokenID) (map[deployment.AccessTokenID]deployment.AccessToken, error) {
			return byID[deployment.AccessTokenID, deployment.AccessToken]{rows: s.tokenSearch, col: schema.DeploymentAccessTokensID, cols: tokenColumns(), uuidOf: uuidOf, keyOf: func(v deployment.AccessToken) deployment.AccessTokenID { return v.ID }}.load(ctx, tx, ids)
		},
	})
}

// BulkGetRule reads each auto scaling rule of ids with the READ of its deployment.
func (s *Store) BulkGetRule(ctx context.Context, ids []deployment.AutoScalingRuleID) (query.Partial[deployment.AutoScalingRuleID, deployment.AutoScalingRule], error) {
	uuidOf := func(id deployment.AutoScalingRuleID) uuid.UUID { return id.UUID() }
	return pipeline.ReadBulk(ctx, s.std.Pipeline, &bulkGet[deployment.AutoScalingRuleID, deployment.AutoScalingRule]{
		op: deployment.BulkGetRuleOperation(), ids: ids,
		owners: func(ctx context.Context, tx pgx.Tx, items []deployment.AutoScalingRuleID) ([]entity.RuntimeID, error) {
			return s.ruleOwners(ctx, tx, items, errcode.Read)
		},
		load: func(ctx context.Context, tx pgx.Tx, ids []deployment.AutoScalingRuleID) (map[deployment.AutoScalingRuleID]deployment.AutoScalingRule, error) {
			return byID[deployment.AutoScalingRuleID, deployment.AutoScalingRule]{rows: s.ruleSearch, col: schema.DeploymentAutoScalingRulesID, cols: ruleColumns(), uuidOf: uuidOf, keyOf: func(v deployment.AutoScalingRule) deployment.AutoScalingRuleID { return v.ID }}.load(ctx, tx, ids)
		},
	})
}

// ReadableSessionIDs returns the ids of the sessions of the replicas of a deployment that the
// acting user may read. It is a pipeline.ReadNested: the parent gate is the READ of the
// deployment and the end gate the READ of each session, and a session the user may not read is
// left out as if it did not exist.
func (s *Store) ReadableSessionIDs(ctx context.Context, id entity.DeploymentID) ([]entity.SessionID, error) {
	res, err := pipeline.ReadNested(ctx, s.std.Pipeline, sessionIDsRead{s: s, id: id})
	if err != nil {
		return nil, err
	}
	if len(res.Failed) > 0 {
		return nil, res.Failed[0].Err
	}
	if len(res.Successes) == 0 {
		return nil, nil
	}
	return res.Successes[0], nil
}

type sessionIDsRead struct {
	s  *Store
	id entity.DeploymentID
}

func (sessionIDsRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: deployment.ListSessionsOperation()}
}

func (sessionIDsRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r sessionIDsRead) Parents() []entity.DeploymentID { return []entity.DeploymentID{r.id} }

// Targets are the sessions of the replicas of the deployment; the gate decides the READ of each.
func (r sessionIDsRead) Targets(ctx context.Context, tx pgx.Tx, _ []entity.DeploymentID) ([]entity.RuntimeID, error) {
	ids, err := r.s.q.SessionIDsOfDeployment(ctx, tx, r.id)
	if err != nil {
		return nil, db.TranslateError(err, deployment.Type(), errcode.Search)
	}
	out := make([]entity.RuntimeID, len(ids))
	for i, id := range ids {
		out[i] = id.Runtime()
	}
	return out, nil
}

func (r sessionIDsRead) Read(ctx context.Context, tx pgx.Tx, _ []entity.DeploymentID, readable pipeline.Readable) ([][]entity.SessionID, error) {
	ids, err := r.s.q.SessionIDsOfDeployment(ctx, tx, r.id)
	if err != nil {
		return nil, db.TranslateError(err, deployment.Type(), errcode.Search)
	}
	allowed := make(map[entity.RuntimeID]bool, len(readable.IDs))
	for _, id := range readable.IDs {
		allowed[id] = true
	}
	out := make([]entity.SessionID, 0, len(ids))
	for _, id := range ids {
		if readable.All || allowed[id.Runtime()] {
			out = append(out, id)
		}
	}
	return [][]entity.SessionID{out}, nil
}

// BulkGetAgent reads each link of a pair with the READ of its deployment. A pair that is not
// linked or whose deployment the caller may not read is in Failed.
func (s *Store) BulkGetAgent(ctx context.Context, pairs []deployment.AgentPair) (query.Partial[deployment.AgentPair, deployment.AgentPair], error) {
	return pipeline.ReadBulk(ctx, s.std.Pipeline, &bulkGet[deployment.AgentPair, deployment.AgentPair]{
		op: deployment.BulkGetAgentOperation(), ids: pairs,
		owners: func(_ context.Context, _ pgx.Tx, items []deployment.AgentPair) ([]entity.RuntimeID, error) {
			out := make([]entity.RuntimeID, len(items))
			for i, p := range items {
				out[i] = p.DeploymentID.Runtime()
			}
			return out, nil
		},
		load: func(ctx context.Context, tx pgx.Tx, pairs []deployment.AgentPair) (map[deployment.AgentPair]deployment.AgentPair, error) {
			deployments, agents := make([]uuid.UUID, len(pairs)), make([]uuid.UUID, len(pairs))
			for i, p := range pairs {
				deployments[i], agents[i] = p.DeploymentID.UUID(), p.AgentID.UUID()
			}
			rows, err := s.q.LinkedAgentPairs(ctx, tx, sqlgen.LinkedAgentPairsParams{DeploymentIds: deployments, AgentIds: agents})
			if err != nil {
				return nil, db.TranslateError(err, deployment.Type(), errcode.Read)
			}
			out := make(map[deployment.AgentPair]deployment.AgentPair, len(rows))
			for _, r := range rows {
				p := deployment.AgentPair{DeploymentID: r.DeploymentID, AgentID: r.AgentID}
				out[p] = p
			}
			return out, nil
		},
	})
}
