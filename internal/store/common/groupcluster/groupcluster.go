package groupcluster

import (
	"bytes"
	"context"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/groupcluster/internal/sqlgen"
)

// Writer writes the cluster of resource groups. Build it with New.
type Writer struct {
	q *sqlgen.Queries
}

// New returns the Writer.
func New() *Writer { return &Writer{q: sqlgen.New()} }

// Selection is the cluster of a resource group and the node label values it selects, in order.
type Selection struct {
	Group   entity.ResourceGroupID
	Cluster entity.ExecutionEnvironmentID
	Values  []string
}

// Reserve locks the group of the selection until the end of the transaction; Values is not read. A
// group that has another cluster is a Conflict; the zero Cluster stands for one that is not made
// yet. A group that does not exist passes: the write that names it fails.
func (w *Writer) Reserve(ctx context.Context, tx pgx.Tx, s Selection, op errcode.Operation) error {
	held, found, err := db.Optional(w.q.LockGroupCluster(ctx, tx, s.Group))
	if err != nil {
		return translate(err, op)
	}
	if found && held != nil && *held != s.Cluster {
		return errcode.NewEntity(groupType(), op, errcode.Conflict).WithMsg("the resource group already has another execution environment")
	}
	return nil
}

// LockClusters locks the clusters in the order of their ids until the end of the transaction,
// before any group. A zero id and a cluster that does not exist are skipped.
func (w *Writer) LockClusters(ctx context.Context, tx pgx.Tx, clusters []entity.ExecutionEnvironmentID, op errcode.Operation) error {
	var none entity.ExecutionEnvironmentID
	for _, id := range slices.SortedFunc(slices.Values(clusters), compareClusters) {
		if id == none {
			continue
		}
		if _, _, err := db.Optional(w.q.LockClusterNodeLabelKey(ctx, tx, id)); err != nil {
			return db.TranslateError(err, entity.ExecutionEnvironmentKind{}.Type(), op)
		}
	}
	return nil
}

func compareClusters(a, b entity.ExecutionEnvironmentID) int {
	left, right := a.UUID(), b.UUID()
	return bytes.Compare(left[:], right[:])
}

// Lock locks the cluster of the selection, unless zero, and then its group until the end of the
// transaction; Values is not read. It returns the cluster the group has, zero for none, and false
// for a group that does not exist. A cluster that does not exist is NotFound.
func (w *Writer) Lock(ctx context.Context, tx pgx.Tx, s Selection, op errcode.Operation) (entity.ExecutionEnvironmentID, bool, error) {
	var none entity.ExecutionEnvironmentID
	if s.Cluster != none {
		if _, err := w.q.LockClusterNodeLabelKey(ctx, tx, s.Cluster); err != nil {
			return none, false, db.TranslateError(err, entity.ExecutionEnvironmentKind{}.Type(), op)
		}
	}
	held, found, err := db.Optional(w.q.LockGroupCluster(ctx, tx, s.Group))
	if err != nil {
		return none, false, translate(err, op)
	}
	if !found || held == nil {
		return none, found, nil
	}
	return *held, true, nil
}

// Set gives the group the cluster of the selection and replaces its values. A group that has
// another cluster, a value another group selected and a second group of a cluster without node
// labels are a Conflict. Values are required for a cluster with a node label key and refused for
// one without.
func (w *Writer) Set(ctx context.Context, tx pgx.Tx, s Selection, op errcode.Operation) error {
	key, err := w.q.LockClusterNodeLabelKey(ctx, tx, s.Cluster)
	if err != nil {
		return db.TranslateError(err, entity.ExecutionEnvironmentKind{}.Type(), op)
	}
	if key.Valid == (len(s.Values) == 0) {
		return errcode.NewEntity(groupType(), op, errcode.InvalidInput).
			WithMsg("label values are required for an execution environment with a node label key, and refused without one")
	}
	if err := w.Reserve(ctx, tx, s, op); err != nil {
		return err
	}
	if !key.Valid {
		other, err := w.q.ClusterHasOtherGroup(ctx, tx, sqlgen.ClusterHasOtherGroupParams{ExecutionEnvironmentID: &s.Cluster, ResourceGroupID: s.Group})
		if err != nil {
			return translate(err, op)
		}
		if other {
			return errcode.NewEntity(groupType(), op, errcode.Conflict).WithMsg("an execution environment without node labels belongs to one resource group")
		}
	}
	if err := w.q.DeleteGroupLabelValues(ctx, tx, s.Group); err != nil {
		return translate(err, op)
	}
	if err := w.q.SetGroupCluster(ctx, tx, sqlgen.SetGroupClusterParams{ID: s.Group, ExecutionEnvironmentID: &s.Cluster}); err != nil {
		return translate(err, op)
	}
	if len(s.Values) == 0 {
		return nil
	}
	return translate(w.q.InsertGroupLabelValues(ctx, tx, sqlgen.InsertGroupLabelValuesParams{
		ResourceGroupID: s.Group, ExecutionEnvironmentID: s.Cluster, LabelValues: s.Values,
	}), op)
}

// Leave takes the cluster of the selection and its values from its group; Values is not read.
// Other groups of the cluster keep theirs. A group that does not have the cluster is not changed.
func (w *Writer) Leave(ctx context.Context, tx pgx.Tx, s Selection, op errcode.Operation) error {
	if err := w.q.DeleteGroupClusterLabelValues(ctx, tx, sqlgen.DeleteGroupClusterLabelValuesParams{ResourceGroupID: s.Group, ExecutionEnvironmentID: s.Cluster}); err != nil {
		return translate(err, op)
	}
	return translate(w.q.ClearGroupCluster(ctx, tx, sqlgen.ClearGroupClusterParams{ID: s.Group, ExecutionEnvironmentID: &s.Cluster}), op)
}

// Remove takes the cluster and its values from every group that has it.
func (w *Writer) Remove(ctx context.Context, tx pgx.Tx, cluster entity.ExecutionEnvironmentID, op errcode.Operation) error {
	if err := w.q.DeleteClusterLabelValues(ctx, tx, cluster); err != nil {
		return translate(err, op)
	}
	return translate(w.q.ClearClusterOfGroups(ctx, tx, &cluster), op)
}

func groupType() entity.Type { return entity.ResourceGroupKind{}.Type() }

func translate(err error, op errcode.Operation) error {
	return db.TranslateError(err, groupType(), op)
}
