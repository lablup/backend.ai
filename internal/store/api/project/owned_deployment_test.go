package projectstore_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
)

// SearchDeployments shows the deployments nothing owns for the READ of deployments and the
// owned ones for the READ of model deployments, and fills managedBy.
func TestSearchDeploymentsSplitsByTheOwner(t *testing.T) {
	e := newRelationEnv(t)
	d := newDomain(t, e.pool)
	projectID := e.project(t, d)
	p := entity.NewID[entity.ProjectKind](projectID)
	owner, _ := e.user(t, d)
	scan := func(sql string, args ...any) uuid.UUID {
		var id uuid.UUID
		if err := e.pool.QueryRow(t.Context(), sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	profile := scan(`INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fifo', '{}') RETURNING id`, "sp"+suffix())
	group := scan(`INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ($1, $2) RETURNING id`, "rg"+suffix(), profile)
	insert := func(name string, managedBy *string) uuid.UUID {
		return scan(`INSERT INTO deployments (name, domain_id, project_id, resource_group_id, owner_id, desired_state, state, state_changed_at,
			replica_count, open_to_public, updated_at, managed_by)
			VALUES ($1, $2, $3, $4, $5, 'ready', 'ready', now(), 1, false, now(), $6) RETURNING id`, name, d.UUID(), projectID, group, owner, managedBy)
	}
	manager := string(deployment.ManagerModelDeployment)
	insert("generic", nil)
	owned := insert("owned", &manager)
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO model_deployments (id) VALUES ($1)`, owned); err != nil {
		t.Fatal(err)
	}

	for name, c := range map[string]struct {
		types []string
		want  []string
	}{
		"deployment":       {[]string{"deployment"}, []string{"generic"}},
		"model deployment": {[]string{"model_deployment"}, []string{"owned"}},
		"both":             {[]string{"deployment", "model_deployment"}, []string{"generic", "owned"}},
		"neither":          {nil, []string{}},
	} {
		ctx := e.actorOfProject(t, d, projectID, c.types...)
		res, err := e.s.SearchDeployments(ctx, p, deployment.SearchInput{})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := []string{}
		for _, it := range res.Items {
			got = append(got, it.Name)
			if (it.Name == "owned") != (it.ManagedBy != nil) {
				t.Errorf("%s: %s managedBy = %v", name, it.Name, it.ManagedBy)
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, c.want) || res.Total != len(c.want) {
			t.Errorf("%s: deployments = %v (total %d), want %v", name, got, res.Total, c.want)
		}
	}
}
