package domainstore_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	domainstore "github.com/lablup/backend.ai/internal/store/api/domain"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/plan"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// labelRow is a row of entity_labels.
type labelRow struct {
	typ        string
	owner      uuid.UUID
	key, value string
}

func (e *env) label(t *testing.T, r labelRow) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(),
		`INSERT INTO entity_labels (entity_type, entity_id, key, value) VALUES ($1, $2, $3, $4)`, r.typ, r.owner, r.key, r.value); err != nil {
		t.Fatal(err)
	}
}

// withLabels searches the domains by the condition on their labels and returns the names of
// the domains named in only, sorted.
func (e *env) withLabels(t *testing.T, f query.EntityLabelRelationFilter, only ...string) ([]string, error) {
	t.Helper()
	spec, _ := domainstore.SpecOf(e.store)
	stmt, err := spec.Statement(search.Query{
		Where:   search.Labels(domain.Type(), f),
		Columns: []schema.AnyCol{schema.DomainsName},
		Skip:    query.Skip{Total: true},
	})
	if err != nil {
		return nil, err
	}
	rows, err := e.pool.Query(t.Context(), stmt.SQL, stmt.Args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		if slices.Contains(only, name) {
			out = append(out, name)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out, nil
}

func str(s string) *string { return &s }

func keyIs(k string) *query.StringFilter   { return &query.StringFilter{Equals: str(k)} }
func valueIs(v string) *query.StringFilter { return &query.StringFilter{Equals: str(v)} }

func TestSearchDomainsByLabels(t *testing.T) {
	e := newEnv(t)
	prod, dev, bare := e.create(t, "prod-site"), e.create(t, "dev-site"), e.create(t, "bare-site")
	e.label(t, labelRow{"domain", prod.ID.UUID(), "env", "prod"})
	e.label(t, labelRow{"domain", prod.ID.UUID(), "tier", "gold"})
	e.label(t, labelRow{"domain", dev.ID.UUID(), "env", "dev"})
	// The label of an entity of another type with the same id is not a label of the domain.
	e.label(t, labelRow{"user", bare.ID.UUID(), "env", "prod"})
	all := []string{"bare-site", "dev-site", "prod-site"}
	yes, no := true, false

	cases := []struct {
		name   string
		filter query.EntityLabelRelationFilter
		want   []string
	}{
		{"some: the domains with the key", query.EntityLabelRelationFilter{Some: &query.EntityLabelFilter{Key: keyIs("env")}}, []string{"dev-site", "prod-site"}},
		{"some: the key and the value of the same label", query.EntityLabelRelationFilter{Some: &query.EntityLabelFilter{Key: keyIs("env"), Value: valueIs("prod")}}, []string{"prod-site"}},
		{"some: the key of one label and the value of another is no match", query.EntityLabelRelationFilter{Some: &query.EntityLabelFilter{Key: keyIs("env"), Value: valueIs("gold")}}, nil},
		{"some: a label that no domain has", query.EntityLabelRelationFilter{Some: &query.EntityLabelFilter{Key: keyIs("zone")}}, nil},
		{"none: the domains without the key, one with no label included", query.EntityLabelRelationFilter{None: &query.EntityLabelFilter{Key: keyIs("tier")}}, []string{"bare-site", "dev-site"}},
		{"every: a domain with no label satisfies it, one with another label does not", query.EntityLabelRelationFilter{Every: &query.EntityLabelFilter{Key: keyIs("env")}}, []string{"bare-site", "dev-site"}},
		{"every: all the labels match", query.EntityLabelRelationFilter{Every: &query.EntityLabelFilter{Value: &query.StringFilter{Contains: str("")}}}, all},
		{"exists true: the domains with a label", query.EntityLabelRelationFilter{Exists: &yes}, []string{"dev-site", "prod-site"}},
		{"exists false: the domains with no label", query.EntityLabelRelationFilter{Exists: &no}, []string{"bare-site"}},
		{"some and none together", query.EntityLabelRelationFilter{
			Some: &query.EntityLabelFilter{Key: keyIs("env")}, None: &query.EntityLabelFilter{Key: keyIs("tier")},
		}, []string{"dev-site"}},
		{"a case differing key is another key", query.EntityLabelRelationFilter{Some: &query.EntityLabelFilter{Key: keyIs("ENV")}}, nil},
		{"the case-insensitive operator", query.EntityLabelRelationFilter{Some: &query.EntityLabelFilter{Key: &query.StringFilter{IEquals: str("ENV")}}}, []string{"dev-site", "prod-site"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := e.withLabels(t, c.filter, all...)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, c.want) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}

	t.Run("of a labeled and an unlabeled domain, only the labeled one is found", func(t *testing.T) {
		got, err := e.withLabels(t, query.EntityLabelRelationFilter{Some: &query.EntityLabelFilter{Key: keyIs("env")}}, "prod-site", "bare-site")
		if err != nil || !slices.Equal(got, []string{"prod-site"}) {
			t.Fatalf("got %v, %v", got, err)
		}
	})

	invalid := []struct {
		name   string
		filter query.EntityLabelRelationFilter
	}{
		{"no mode", query.EntityLabelRelationFilter{}},
		{"some with no condition", query.EntityLabelRelationFilter{Some: &query.EntityLabelFilter{}}},
		{"every with a condition that has no operator", query.EntityLabelRelationFilter{Every: &query.EntityLabelFilter{Key: &query.StringFilter{}}}},
		{"none with a UUID filter that has no operator", query.EntityLabelRelationFilter{None: &query.EntityLabelFilter{EntityID: &query.UUIDFilter{}}}},
	}
	for _, c := range invalid {
		t.Run("invalid: "+c.name, func(t *testing.T) {
			_, err := e.withLabels(t, c.filter, all...)
			wantKind(t, err, errcode.InvalidInput)
		})
	}

	t.Run("the statement reads entity_labels by index", func(t *testing.T) {
		spec, _ := domainstore.SpecOf(e.store)
		for name, f := range map[string]query.EntityLabelRelationFilter{
			"some":   {Some: &query.EntityLabelFilter{Key: keyIs("env"), Value: valueIs("prod")}},
			"every":  {Every: &query.EntityLabelFilter{Key: keyIs("env")}},
			"none":   {None: &query.EntityLabelFilter{Key: keyIs("env")}},
			"exists": {Exists: &yes},
		} {
			stmt, err := spec.Statement(search.Query{Where: search.Labels(domain.Type(), f), Columns: []schema.AnyCol{schema.DomainsID}})
			if err != nil {
				t.Fatal(err)
			}
			rels := e.seqScans(t, stmt)
			if slices.Contains(rels, "entity_labels") {
				t.Errorf("%s has a Seq Scan on entity_labels:\n%s", name, stmt.SQL)
			}
		}
	})
}

// seqScans returns the relations of the Seq Scans in the plan of stmt with sequential scans
// turned off, so a scan that remains has no index to use.
func (e *env) seqScans(t *testing.T, stmt search.Statement) []string {
	t.Helper()
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if _, err := tx.Exec(t.Context(), "SET LOCAL enable_seqscan = off"); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := tx.QueryRow(t.Context(), "EXPLAIN (FORMAT JSON) "+stmt.SQL, stmt.Args...).Scan(&raw); err != nil {
		t.Fatalf("%v\n%s", err, stmt.SQL)
	}
	rels, err := plan.SeqScans(raw)
	if err != nil {
		t.Fatal(err)
	}
	return rels
}

func wantKind(t *testing.T, err error, kind errcode.Kind) {
	t.Helper()
	if !errors.Is(err, kind) {
		t.Fatalf("err = %v, want kind %s", err, kind)
	}
}

func TestGlobalSearchFiltersByLabelsAndReadsTheResourcePolicy(t *testing.T) {
	e := newEnv(t)
	tagged := e.create(t, "tagged-site")
	e.create(t, "plain-site")
	e.label(t, labelRow{typ: string(domain.Type()), owner: tagged.ID.UUID(), key: "env", value: "prod"})
	key := "env"
	res, err := e.store.GlobalSearch(e.admin, domain.SearchInput{
		Filter: domain.Filter{Labels: &query.EntityLabelRelationFilter{Some: &query.EntityLabelFilter{Key: &query.StringFilter{Equals: &key}}}},
		Page:   query.Page{Limit: new(50)},
	})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != tagged.ID {
		t.Fatalf("search = %+v, %v, want only the labelled domain", res.Items, err)
	}
	if res.Items[0].ResourcePolicyID != nil {
		t.Fatalf("resource policy = %v, want none for a new domain", res.Items[0].ResourcePolicyID)
	}
}

func TestGetReadsTheResourcePolicy(t *testing.T) {
	e := newEnv(t)
	d := e.create(t, "governed-site")
	var policy uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO resource_policies (name, is_user_default, is_project_default, default_for_unspecified) VALUES ($1, false, false, 'UNLIMITED') RETURNING id`, "p-"+uuid.Must(uuid.NewV7()).String()).Scan(&policy); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE domains SET resource_policy_id = $1 WHERE id = $2`, policy, d.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	got, err := e.store.Get(e.admin, d.ID)
	if err != nil || got.ResourcePolicyID == nil || got.ResourcePolicyID.UUID() != policy {
		t.Fatalf("get = %+v, %v, want the resource policy", got, err)
	}
}
