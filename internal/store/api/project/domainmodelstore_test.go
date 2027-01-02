package projectstore_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/domain/domainstoretest"
	"github.com/lablup/backend.ai/internal/store/api/user/userstoretest"
)

// A user made in a new domain is in the model-store project that the domain create made.
func TestAUserOfANewDomainIsInItsModelStore(t *testing.T) {
	pool := dbtest.New(t)
	s, e := newCreateStoreOn(t, pool, false)
	d := domainstoretest.New(t, pool).Create(t, "fresh")
	name := "u" + suffix()
	u, err := userstoretest.New(t, pool, nil).Create(e.ctx, user.CreateInput{DomainID: d.ID, Email: name + "@example.com", Username: name})
	require.NoError(t, err)

	res, err := s.ScopedSearch(e.ctx, []project.Scope{project.UserScope(u.ID)}, project.SearchInput{})
	require.NoError(t, err)
	require.True(t, slices.ContainsFunc(res.Items, func(p project.Project) bool {
		return p.DomainID == d.ID && p.Type == project.KindModelStore && p.Name == project.ModelStoreName
	}), "projects of the user = %+v", res.Items)
}
