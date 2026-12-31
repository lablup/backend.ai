package recipestore_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// revision is the settings of in as a new revision.
func revision(t *testing.T, in recipe.CreateInput) recipe.RevisionInput {
	t.Helper()
	raw := func(s recipe.Settings) []byte {
		b, err := recipe.Marshal(s)
		require.NoError(t, err)
		return b
	}
	out := recipe.RevisionInput{Common: raw(in.Common), Inputs: in.Inputs, Unsupported: in.Unsupported}
	for _, c := range in.Configurations {
		g := recipe.RevisionConfiguration{Name: c.Name, Order: c.Order, Condition: c.Condition}
		if c.Settings != nil {
			g.Settings = raw(c.Settings)
		}
		out.Configurations = append(out.Configurations, g)
	}
	return out
}

// verify marks every support of the revision verified by the user.
func (e *env) verify(t *testing.T, id recipeentity.RevisionID) {
	t.Helper()
	_, err := e.pool.Exec(t.Context(), `UPDATE recipe_device_supports SET status = 'verified', verified_by = $2, verified_at = now()
		WHERE revision_id = $1 AND configuration_id IS NOT NULL`, id, e.user)
	require.NoError(t, err)
}

// statuses is the status of the support of each configuration of a revision, by name.
func statuses(v recipe.SavedRevision) map[string]recipe.SupportStatus {
	out := map[string]recipe.SupportStatus{}
	for _, c := range v.Configurations {
		for _, s := range v.Supports {
			if s.ConfigurationID != nil && *s.ConfigurationID == c.ID {
				out[c.Name] = s.Status
			}
		}
	}
	return out
}

// firstVerified is a recipe of the user whose first revision is verified on every device.
func (e *env) firstVerified(t *testing.T) (recipe.Recipe, recipe.CreateInput) {
	t.Helper()
	in := e.input(t, "vllm")
	made, err := e.store.Create(e.member, in)
	require.NoError(t, err)
	e.verify(t, made.Revision.ID)
	got, err := e.store.Get(e.member, made.ID)
	require.NoError(t, err)
	return got, in
}

// writer gives the user of e the UPDATE of its own recipes.
func (e *env) writer(t *testing.T) {
	t.Helper()
	seed.NewRole(t, e.pool, seed.Role{Scope: e.user.Runtime(), Users: []entity.UserID{e.user}, Grants: []seed.Grant{
		{On: recipe.Type(), Perm: rbac.PermissionUpdate},
	}})
}

func TestARevisionKeepsTheVerificationOfTheSameSettings(t *testing.T) {
	e := newEnv(t)
	e.writer(t)
	const (
		verified   = recipe.StatusVerified
		unverified = recipe.StatusUnverified
	)
	cases := map[string]struct {
		change func(in *recipe.CreateInput)
		want   map[string]recipe.SupportStatus
	}{
		"nothing changed": {func(*recipe.CreateInput) {}, map[string]recipe.SupportStatus{"h100": verified, "a100": verified}},
		"one configuration": {func(in *recipe.CreateInput) {
			in.Configurations[0].Settings = settings(t, `{"tag":"bf16"}`)
		}, map[string]recipe.SupportStatus{"h100": unverified, "a100": verified}},
		"the common settings": {func(in *recipe.CreateInput) {
			in.Common = settings(t, `{"imageId":"`+e.image.String()+`","resources":[{"slotName":"cuda.device","quantity":"2"}]}`)
		}, map[string]recipe.SupportStatus{"h100": unverified, "a100": unverified}},
		"the inputs": {func(in *recipe.CreateInput) {
			in.Inputs[0].Required = true
		}, map[string]recipe.SupportStatus{"h100": unverified, "a100": unverified}},
		"a new name": {func(in *recipe.CreateInput) {
			in.Configurations[0].Name = "h100-new"
		}, map[string]recipe.SupportStatus{"h100-new": unverified, "a100": verified}},
		"another device": {func(in *recipe.CreateInput) {
			in.Configurations[0].Condition, in.Configurations[1].Condition = named(e.a100), named(e.h100)
		}, map[string]recipe.SupportStatus{"h100": unverified, "a100": unverified}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			in := e.input(t, name)
			made, err := e.store.Create(e.member, in)
			require.NoError(t, err)
			e.verify(t, made.Revision.ID)
			tc.change(&in)
			next, err := e.store.AddRevision(e.member, made.ID, revision(t, in))
			require.NoError(t, err)
			require.Equal(t, int32(2), next.Number)
			require.Equal(t, tc.want, statuses(next))
			got, err := e.store.Get(e.member, made.ID)
			require.NoError(t, err)
			require.Equal(t, next, got.Revision, "the new revision is the current one")
			for _, s := range next.Supports {
				if s.Status == verified {
					require.Equal(t, e.user, *s.VerifiedBy)
					require.NotNil(t, s.VerifiedAt)
				}
			}
		})
	}
}

// The revision before is the one of the number before, not the current one.
func TestARevisionComparesWithTheNumberBefore(t *testing.T) {
	e := newEnv(t)
	e.writer(t)
	first, in := e.firstVerified(t)
	changed := e.input(t, "vllm")
	changed.Configurations[0].Settings = settings(t, `{"tag":"bf16"}`)
	_, err := e.store.AddRevision(e.member, first.ID, revision(t, changed))
	require.NoError(t, err)
	_, err = e.store.ActivateRevision(e.member, first.ID, first.Revision.ID)
	require.NoError(t, err)
	third, err := e.store.AddRevision(e.member, first.ID, revision(t, in))
	require.NoError(t, err)
	require.Equal(t, int32(3), third.Number)
	require.Equal(t, recipe.StatusUnverified, statuses(third)["h100"])
}

func TestAGenericAndACPUConfigurationKeepTheirVerification(t *testing.T) {
	e := newEnv(t)
	in := recipe.CreateInput{
		Name: "mixed", Kind: recipe.KindSession, ScopeType: recipe.ScopeProject, ProjectID: &e.project,
		Common: settings(t, `{}`),
		Configurations: []recipe.Configuration{
			{Name: "cpu", Order: 1, Condition: recipe.DeviceCondition{Type: recipe.ConditionCPU}},
			{Name: "gpu", Order: 2, Settings: settings(t, `{"resources":[{"slotName":"cuda.device","quantity":"1"}]}`),
				Condition: recipe.DeviceCondition{Type: recipe.ConditionGeneric, MinMemory: &recipe.Size{Expr: "1073741824"}}},
		},
	}
	made, err := e.store.Create(e.admin, in)
	require.NoError(t, err)
	e.verify(t, made.Revision.ID)
	// A generic configuration has a row once a device is verified on it.
	for _, m := range []devicemodelentity.DeviceModelID{e.h100, e.a100} {
		_, err := e.pool.Exec(t.Context(), `INSERT INTO recipe_device_supports (revision_id, configuration_id, device_model_id, status, verified_at)
			VALUES ($1, $2, $3, 'verified', now())`, made.Revision.ID, made.Revision.Configurations[1].ID, m)
		require.NoError(t, err)
	}
	got, err := e.store.Get(e.admin, made.ID)
	require.NoError(t, err)
	require.Empty(t, got.Revision.Configurations[1].Condition.DeviceModelIDs)
	marked := func(v recipe.SavedRevision, model devicemodelentity.DeviceModelID) recipe.DeviceSupport {
		i := slices.IndexFunc(v.Supports, func(s recipe.DeviceSupport) bool {
			return s.DeviceModelID != nil && *s.DeviceModelID == model
		})
		require.GreaterOrEqual(t, i, 0)
		return v.Supports[i]
	}
	same, err := e.store.AddRevision(e.admin, made.ID, revision(t, in))
	require.NoError(t, err)
	before, after := marked(got.Revision, e.h100), marked(same, e.h100)
	require.Equal(t, recipe.StatusVerified, after.Status)
	require.Equal(t, before.VerifiedBy, after.VerifiedBy)
	require.Equal(t, before.VerifiedAt, after.VerifiedAt)

	in.Unsupported = []recipe.UnsupportedDevice{{DeviceModelID: e.a100, Reason: "too old"}}
	next, err := e.store.AddRevision(e.admin, made.ID, revision(t, in))
	require.NoError(t, err)
	var kept []string
	for _, s := range next.Supports {
		if s.Status == recipe.StatusVerified {
			if s.DeviceModelID == nil {
				kept = append(kept, "cpu")
			} else {
				require.Equal(t, e.h100, *s.DeviceModelID)
				kept = append(kept, "h100")
			}
		}
	}
	slices.Sort(kept)
	require.Equal(t, []string{"cpu", "h100"}, kept)

	in.Configurations[1].Condition.MinMemory = &recipe.Size{Expr: "2147483648"}
	changed, err := e.store.AddRevision(e.admin, made.ID, revision(t, in))
	require.NoError(t, err)
	for _, s := range changed.Supports {
		if s.ConfigurationID != nil && *s.ConfigurationID == changed.Configurations[1].ID {
			require.Equal(t, recipe.StatusUnverified, s.Status)
		}
	}
}

func TestActivateBringsBackTheSettingsAndTheStatuses(t *testing.T) {
	e := newEnv(t)
	e.writer(t)
	first, _ := e.firstVerified(t)
	changed := e.input(t, "vllm")
	changed.Common = settings(t, `{"resources":[{"slotName":"cuda.device","quantity":"2"}]}`)
	_, err := e.store.AddRevision(e.member, first.ID, revision(t, changed))
	require.NoError(t, err)
	// The image of an earlier revision is not checked again.
	_, err = e.pool.Exec(t.Context(), `DELETE FROM images WHERE id = $1`, e.other)
	require.NoError(t, err)

	got, err := e.store.ActivateRevision(e.member, first.ID, first.Revision.ID)
	require.NoError(t, err)
	require.Equal(t, first.Revision.ID, got.Revision.ID)
	require.Equal(t, first.Revision.Common, got.Revision.Common)
	require.Equal(t, statuses(first.Revision), statuses(got.Revision))
	require.True(t, got.UpdatedAt.After(first.UpdatedAt))

	again, err := e.store.ActivateRevision(e.member, first.ID, first.Revision.ID)
	require.NoError(t, err)
	require.Equal(t, got.UpdatedAt, again.UpdatedAt)
}

func TestARevisionOfAnotherRecipeIsNotMadeCurrent(t *testing.T) {
	e := newEnv(t)
	e.writer(t)
	mine, err := e.store.Create(e.member, e.input(t, "mine"))
	require.NoError(t, err)
	other, err := e.store.Create(e.member, e.input(t, "other"))
	require.NoError(t, err)
	for _, id := range []recipeentity.RevisionID{other.Revision.ID, entity.NewFieldID[recipeentity.RevisionKind](uuid.Must(uuid.NewV7()))} {
		_, err := e.store.ActivateRevision(e.admin, mine.ID, id)
		require.ErrorIs(t, err, errcode.NotFound)
	}
	got, err := e.store.Get(e.member, mine.ID)
	require.NoError(t, err)
	require.Equal(t, mine.Revision.ID, got.Revision.ID)
}

func TestWritesOfRevisionsNeedTheUpdateAndAReadyRecipe(t *testing.T) {
	e := newEnv(t)
	made, err := e.store.Create(e.member, e.input(t, "vllm"))
	require.NoError(t, err)
	in := revision(t, e.input(t, "vllm"))
	for _, ctx := range []context.Context{e.member, e.outsider} {
		_, err = e.store.AddRevision(ctx, made.ID, in)
		require.ErrorIs(t, err, errcode.Forbidden)
		_, err = e.store.ActivateRevision(ctx, made.ID, made.Revision.ID)
		require.ErrorIs(t, err, errcode.Forbidden)
	}
	missing := entity.NewID[recipeentity.Kind](uuid.Must(uuid.NewV7()))
	_, err = e.store.AddRevision(e.admin, missing, in)
	require.ErrorIs(t, err, errcode.NotFound)
	_, err = e.store.SearchRevisions(e.admin, missing, recipe.RevisionSearchInput{})
	require.ErrorIs(t, err, errcode.NotFound)
	_, err = e.store.SearchRevisions(e.outsider, made.ID, recipe.RevisionSearchInput{})
	require.ErrorIs(t, err, errcode.Forbidden)

	e.writer(t)
	invalid := e.input(t, "vllm")
	invalid.Configurations = nil
	_, err = e.store.AddRevision(e.member, made.ID, revision(t, invalid))
	require.ErrorIs(t, err, errcode.InvalidInput)

	hidden := e.addImage(t, seed.NewProject(t, e.pool, seed.Project{Domain: e.domain}))
	unreadable := e.input(t, "vllm")
	unreadable.Common = common(t, hidden)
	_, err = e.store.AddRevision(e.member, made.ID, revision(t, unreadable))
	require.ErrorIs(t, err, errcode.Forbidden)
	require.NotContains(t, err.Error(), hidden.String())

	_, err = e.pool.Exec(t.Context(), `UPDATE recipes SET state = 'deleted', deleted_at = now() WHERE id = $1`, made.ID)
	require.NoError(t, err)
	_, err = e.store.AddRevision(e.member, made.ID, in)
	require.ErrorIs(t, err, errcode.Conflict)
	_, err = e.store.ActivateRevision(e.member, made.ID, made.Revision.ID)
	require.ErrorIs(t, err, errcode.Conflict)
	res, err := e.store.SearchRevisions(e.member, made.ID, recipe.RevisionSearchInput{})
	require.NoError(t, err, "the revisions of a deleted recipe are read")
	require.Equal(t, 1, res.Total)
}

func TestConcurrentRevisionsTakeTheNextNumbers(t *testing.T) {
	e := newEnv(t)
	e.writer(t)
	made, err := e.store.Create(e.member, e.input(t, "vllm"))
	require.NoError(t, err)
	in := revision(t, e.input(t, "vllm"))

	// Both writes wait for the recipe before either takes a number.
	blocker, err := e.pool.Begin(t.Context())
	require.NoError(t, err)
	defer func() { _ = blocker.Rollback(context.WithoutCancel(t.Context())) }()
	_, err = blocker.Exec(t.Context(), `SELECT id FROM recipes WHERE id = $1 FOR UPDATE`, made.ID)
	require.NoError(t, err)
	type result struct {
		v   recipe.SavedRevision
		err error
	}
	done := make(chan result, 2)
	for range 2 {
		go func() {
			v, err := e.store.AddRevision(e.member, made.ID, in)
			done <- result{v: v, err: err}
		}()
	}
	require.Eventually(t, func() bool {
		var n int
		err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n)
		return err == nil && n == 2
	}, 10*time.Second, 20*time.Millisecond)
	require.NoError(t, blocker.Commit(t.Context()))

	var numbers []int32
	for range 2 {
		r := <-done
		require.NoError(t, r.err)
		numbers = append(numbers, r.v.Number)
	}
	slices.Sort(numbers)
	require.Equal(t, []int32{2, 3}, numbers)
	rows, err := e.pool.Query(t.Context(), `SELECT number FROM recipe_revisions WHERE recipe_id = $1 ORDER BY number`, made.ID)
	require.NoError(t, err)
	stored, err := pgx.CollectRows(rows, pgx.RowTo[int32])
	require.NoError(t, err)
	require.Equal(t, []int32{1, 2, 3}, stored)
}

func TestSearchRevisionsReadsAPageWithAFixedNumberOfStatements(t *testing.T) {
	e := newEnv(t)
	e.writer(t)
	made, err := e.store.Create(e.member, e.input(t, "vllm"))
	require.NoError(t, err)
	for range 3 {
		_, err := e.store.AddRevision(e.member, made.ID, revision(t, e.input(t, "vllm")))
		require.NoError(t, err)
	}
	search := func(in recipe.RevisionSearchInput) (query.Result[recipe.SavedRevision], int64) {
		e.statements.n.Store(0)
		res, err := e.store.SearchRevisions(e.member, made.ID, in)
		require.NoError(t, err)
		return res, e.statements.n.Load()
	}
	numbers := func(res query.Result[recipe.SavedRevision]) []int32 {
		var out []int32
		for _, v := range res.Items {
			out = append(out, v.Number)
			require.Len(t, v.Configurations, 2)
		}
		return out
	}
	// The default order follows the numbers, not the times of the revisions.
	_, err = e.pool.Exec(t.Context(), `UPDATE recipe_revisions SET created_at = now() + interval '1 hour' WHERE recipe_id = $1 AND number = 1`, made.ID)
	require.NoError(t, err)
	all, many := search(recipe.RevisionSearchInput{})
	require.Equal(t, []int32{4, 3, 2, 1}, numbers(all))
	require.Equal(t, 4, all.Total)

	one, few := search(recipe.RevisionSearchInput{
		Filter: recipe.RevisionFilter{RevisionNumber: &query.IntFilter{Equals: ptr(int64(2))}},
	})
	require.Equal(t, []int32{2}, numbers(one))
	require.Equal(t, 1, one.Total)
	require.Equal(t, few, many)

	ascending, _ := search(recipe.RevisionSearchInput{
		Order: []query.Order[recipe.RevisionOrderField]{{Field: recipe.OrderRevisionNumber, Direction: query.Asc}},
	})
	require.Equal(t, []int32{1, 2, 3, 4}, numbers(ascending))
}
