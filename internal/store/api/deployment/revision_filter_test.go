package deploymentstore_test

import (
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// NOT of a revision filter, in the revision search and under some, every and none of the
// revisions of a deployment.
func TestRevisionFilterInTheRevisionSearchAndOnDeployments(t *testing.T) {
	e := newEnv(t)
	first, second := e.image(t), e.image(t)
	create := func(name string) entity.DeploymentID {
		t.Helper()
		got, err := e.store.Create(e.admin, deployment.CreateInput{
			ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group), Name: name,
			Revision: deployment.RevisionInput{ImageID: &first},
		})
		if err != nil {
			t.Fatal(err)
		}
		return got.ID
	}
	both, one := create("both"), create("one")
	if _, err := e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: both, Revision: deployment.RevisionInput{ImageID: &second}}); err != nil {
		t.Fatal(err)
	}
	image := second.UUID()
	ofSecond := deployment.RevisionFilter{ImageID: &query.UUIDFilter{Equals: &image}}
	notSecond := deployment.RevisionFilter{Not: []deployment.RevisionFilter{ofSecond}}

	for name, c := range map[string]struct {
		filter deployment.RevisionFilter
		want   int
	}{"equals": {ofSecond, 1}, "NOT": {notSecond, 2}} {
		res, err := e.store.AdminSearchRevisions(e.admin, deployment.Search[deployment.RevisionFilter, deployment.RevisionOrder]{Filter: c.filter})
		if err != nil || res.Total != c.want {
			t.Errorf("%s: revisions = %d, %v, want %d", name, res.Total, err, c.want)
		}
	}

	for name, c := range map[string]struct {
		relation query.Relation[deployment.RevisionFilter]
		want     []entity.DeploymentID
	}{
		"some":     {query.Relation[deployment.RevisionFilter]{Some: &ofSecond}, []entity.DeploymentID{both}},
		"every":    {query.Relation[deployment.RevisionFilter]{Every: &notSecond}, []entity.DeploymentID{one}},
		"none":     {query.Relation[deployment.RevisionFilter]{None: &ofSecond}, []entity.DeploymentID{one}},
		"some NOT": {query.Relation[deployment.RevisionFilter]{Some: &notSecond}, []entity.DeploymentID{both, one}},
	} {
		res, err := e.store.GlobalSearch(e.admin, deployment.SearchInput{Filter: deployment.Filter{Revisions: &c.relation}})
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []entity.DeploymentID{both, one} {
			got := slices.ContainsFunc(res.Items, func(d deployment.Deployment) bool { return d.ID == id })
			if want := slices.Contains(c.want, id); got != want {
				t.Errorf("%s: deployment %v match = %v, want %v", name, id, got, want)
			}
		}
	}
}
