package sessiontemplatestore_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
)

// names returns the names of the templates the filter finds, among the templates of prefix.
func (e *env) names(t *testing.T, prefix string, f sessiontemplate.Filter) []string {
	t.Helper()
	f.Name = &query.StringFilter{StartsWith: ptr(prefix)}
	res, err := e.store.GlobalSearch(e.admin, sessiontemplate.SearchInput{Filter: f, Page: query.Page{Limit: ptr(10)}})
	require.NoError(t, err)
	out := make([]string, len(res.Items))
	for i, v := range res.Items {
		out[i] = v.Name
	}
	return out
}

func TestSearchByTheKernelGroupsOfTheTemplate(t *testing.T) {
	e := newEnv(t)
	e.addSlot(t, "cpu")
	prefix := "groups-" + uuid.Must(uuid.NewV7()).String() + "-"
	_, err := e.store.Create(e.admin, input(prefix+"single"))
	require.NoError(t, err)
	multi := input(prefix + "multi")
	multi.ClusterMode = sessiontemplate.ClusterMultiNode
	multi.KernelGroups = append(multi.KernelGroups, sessiontemplate.KernelGroup{
		Role: "worker", ReplicaCount: 2, ResourceSlots: []sessiontemplate.Slot{{SlotName: "cpu", Quantity: "1"}},
	})
	_, err = e.store.Create(e.admin, multi)
	require.NoError(t, err)

	worker := &sessiontemplate.KernelGroupFilter{Role: &query.StringFilter{Equals: ptr("worker")}}
	rel := func(r query.Relation[sessiontemplate.KernelGroupFilter]) sessiontemplate.Filter {
		return sessiontemplate.Filter{KernelGroups: &r}
	}
	require.Equal(t, []string{prefix + "multi"}, e.names(t, prefix, rel(query.Relation[sessiontemplate.KernelGroupFilter]{Some: worker})))
	require.Equal(t, []string{prefix + "single"}, e.names(t, prefix, rel(query.Relation[sessiontemplate.KernelGroupFilter]{None: worker})))
	require.ElementsMatch(t, []string{prefix + "single", prefix + "multi"},
		e.names(t, prefix, rel(query.Relation[sessiontemplate.KernelGroupFilter]{Exists: ptr(true)})))
}

func TestSearchByTheLabelsOfTheTemplate(t *testing.T) {
	e := newEnv(t)
	e.addSlot(t, "cpu")
	prefix := "labels-" + uuid.Must(uuid.NewV7()).String() + "-"
	tagged, err := e.store.Create(e.admin, input(prefix+"tagged"))
	require.NoError(t, err)
	_, err = e.store.Create(e.admin, input(prefix+"plain"))
	require.NoError(t, err)
	_, err = e.pool.Exec(t.Context(),
		`INSERT INTO entity_labels (entity_type, entity_id, key, value) VALUES ($1, $2, 'env', 'prod')`, string(sessiontemplate.Type()), tagged.ID.UUID())
	require.NoError(t, err)

	some := sessiontemplate.Filter{Labels: &query.EntityLabelRelationFilter{Some: &query.EntityLabelFilter{Key: &query.StringFilter{Equals: ptr("env")}}}}
	require.Equal(t, []string{prefix + "tagged"}, e.names(t, prefix, some))
	none := sessiontemplate.Filter{Labels: &query.EntityLabelRelationFilter{Exists: ptr(false)}}
	require.Equal(t, []string{prefix + "plain"}, e.names(t, prefix, none))
}

func TestSearchNegationsKeepTheTemplatesWithoutAProject(t *testing.T) {
	e := newEnv(t)
	e.addSlot(t, "cpu")
	prefix := "project-" + uuid.Must(uuid.NewV7()).String() + "-"
	set, err := e.store.Create(e.admin, input(prefix+"set"))
	require.NoError(t, err)
	_, err = e.store.Create(e.admin, input(prefix+"none"))
	require.NoError(t, err)

	// The project is not created: the foreign keys are off.
	project := uuid.Must(uuid.NewV7())
	ctx := t.Context()
	tx, err := e.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SET LOCAL session_replication_role = replica`)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `UPDATE session_templates SET project_id = $2 WHERE id = $1`, set.ID.UUID(), project)
	require.NoError(t, err)
	require.NoError(t, tx.Commit(ctx))

	by := func(f query.UUIDFilter) []string { return e.names(t, prefix, sessiontemplate.Filter{ProjectID: &f}) }
	require.Equal(t, []string{prefix + "set"}, by(query.UUIDFilter{Equals: &project}))
	require.Equal(t, []string{prefix + "none"}, by(query.UUIDFilter{NotEquals: &project}))
	require.Equal(t, []string{prefix + "none"}, by(query.UUIDFilter{NotIn: []uuid.UUID{project}}))
}
