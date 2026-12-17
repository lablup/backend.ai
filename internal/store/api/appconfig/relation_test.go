package appconfigstore_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func eqString(s string) *query.StringFilter { return &query.StringFilter{Equals: &s} }

// label tags a row of the entity type with the label env=prod.
func (e *env) label(t *testing.T, typ string, id uuid.UUID) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(),
		`INSERT INTO entity_labels (entity_type, entity_id, key, value) VALUES ($1, $2, 'env', 'prod')`, typ, id); err != nil {
		t.Fatal(err)
	}
}

func withLabel() *query.EntityLabelRelationFilter {
	return &query.EntityLabelRelationFilter{Some: &query.EntityLabelFilter{Key: eqString("env")}}
}

func TestFragmentSearchByLabelsFindsTheLabelledFragments(t *testing.T) {
	e := newEnv(t)
	tagged := e.publicFragment(t, "tagged", `{}`)
	e.publicFragment(t, "plain", `{}`)
	e.label(t, string(appconfig.FragmentType()), tagged.ID.UUID())
	res, err := e.fragments.GlobalSearch(e.admin, appconfig.FragmentSearchInput{Filter: appconfig.FragmentFilter{Labels: withLabel()}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].ID != tagged.ID {
		t.Fatalf("fragments = %+v, want only the labelled fragment", res.Items)
	}
}

func TestFragmentSearchByDefinitionFindsTheFragmentsOfTheDefinition(t *testing.T) {
	e := newEnv(t)
	ui := e.publicFragment(t, "ui", `{}`)
	e.publicFragment(t, "cli", `{}`)
	some := appconfig.FragmentFilter{Definition: &query.Relation[appconfig.DefinitionFilter]{
		Some: &appconfig.DefinitionFilter{Name: eqString("ui")},
	}}
	res, err := e.fragments.GlobalSearch(e.admin, appconfig.FragmentSearchInput{Filter: some})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].ID != ui.ID {
		t.Fatalf("some = %+v, want only the fragment of the definition ui", res.Items)
	}
	none := appconfig.FragmentFilter{Definition: &query.Relation[appconfig.DefinitionFilter]{
		None: &appconfig.DefinitionFilter{Name: eqString("ui")},
	}}
	res, err = e.fragments.GlobalSearch(e.admin, appconfig.FragmentSearchInput{Filter: none})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].ID == ui.ID {
		t.Fatalf("none = %+v, want only the fragment of the other definition", res.Items)
	}
}

func TestFragmentSearchByTheLabelsOfTheDefinition(t *testing.T) {
	e := newEnv(t)
	tagged := e.publicFragment(t, "tagged", `{}`)
	e.publicFragment(t, "plain", `{}`)
	e.label(t, string(appconfig.DefinitionType()), tagged.DefinitionID.UUID())
	f := appconfig.FragmentFilter{Definition: &query.Relation[appconfig.DefinitionFilter]{
		Some: &appconfig.DefinitionFilter{Labels: withLabel()},
	}}
	res, err := e.fragments.GlobalSearch(e.admin, appconfig.FragmentSearchInput{Filter: f})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].ID != tagged.ID {
		t.Fatalf("fragments = %+v, want only the fragment of the labelled definition", res.Items)
	}
}

func TestDefinitionSearchByLabelsFindsTheLabelledDefinitions(t *testing.T) {
	e := newEnv(t)
	tagged := e.publicFragment(t, "tagged", `{}`)
	e.publicFragment(t, "plain", `{}`)
	e.label(t, string(appconfig.DefinitionType()), tagged.DefinitionID.UUID())
	res, err := e.defs.GlobalSearch(e.admin, appconfig.DefinitionSearchInput{Filter: appconfig.DefinitionFilter{Labels: withLabel()}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].ID != tagged.DefinitionID {
		t.Fatalf("definitions = %+v, want only the labelled definition", res.Items)
	}
}

func TestAllowListSearchByLabelsFindsTheLabelledItems(t *testing.T) {
	e := newEnv(t)
	tagged, err := e.defs.Create(e.admin, appconfig.DefinitionCreateInput{Name: "tagged"})
	if err != nil {
		t.Fatal(err)
	}
	plain, err := e.defs.Create(e.admin, appconfig.DefinitionCreateInput{Name: "plain"})
	if err != nil {
		t.Fatal(err)
	}
	item, err := e.allow.Create(e.admin, appconfig.AllowListItemCreateInput{DefinitionID: tagged.ID, ScopeType: appconfig.ScopePublic})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.allow.Create(e.admin, appconfig.AllowListItemCreateInput{DefinitionID: plain.ID, ScopeType: appconfig.ScopePublic}); err != nil {
		t.Fatal(err)
	}
	e.label(t, string(appconfig.AllowListItemType()), item.ID.UUID())
	res, err := e.allow.GlobalSearch(e.admin, appconfig.AllowListItemSearchInput{Filter: appconfig.AllowListItemFilter{Labels: withLabel()}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].ID != item.ID {
		t.Fatalf("items = %+v, want only the labelled item", res.Items)
	}
}
