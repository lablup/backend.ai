package deploymentstore_test

import (
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// A list shows an owned deployment whether or not managed_by agrees with the row of the owner.
func TestListShowsAnOwnedDeploymentToTheReadOfDeployments(t *testing.T) {
	e := newEnv(t)
	s := e.ownedSetup(t)
	e.exec(t, `UPDATE deployments SET managed_by = NULL WHERE id = $1`, s.owned.UUID())
	if got := e.searchNames(t, e.projectUser(t, deployment.Type())); !slices.Equal(got, []string{"generic", "owned"}) {
		t.Fatalf("names = %v", got)
	}
}

// The model deployment methods need the same permission of the deployment.
func TestModelDeploymentReadNeedsTheReadOfTheDeployment(t *testing.T) {
	e := newEnv(t)
	m := e.servedModel(t)
	reader := e.grantedUser(t, map[entity.Type]rbac.Permission{deployment.Type(): rbac.PermissionRead})
	if _, err := e.store.GetModel(reader, m.id); err != nil {
		t.Fatal(err)
	}
	_, err := e.store.PurgeModel(reader, m.id)
	wantKind(t, err, errcode.Forbidden)
}
