package containerregistry_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

type registryRow struct {
	Name     string
	Type     string
	Settings entityext.Settings
}

type registryScanner struct{}

func (registryScanner) Scan(r search.Row) (registryRow, error) {
	var v registryRow
	err := r.Scan(&v.Name, &v.Type, &v.Settings)
	return v, err
}

func registryColumns() []schema.AnyCol {
	return []schema.AnyCol{schema.ContainerRegistriesRegistryName, schema.ContainerRegistriesType, schema.ContainerRegistriesSettings}
}

func registrySpec(t *testing.T) *search.Spec {
	t.Helper()
	s, err := search.NewSpec(search.SpecOptions{
		Table: schema.ContainerRegistries, Entity: entity.ContainerRegistryKind{}.Type(),
		ID: schema.ContainerRegistriesID, CreatedAt: schema.ContainerRegistriesCreatedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// The query keys of the registry (`owner_kind` of github, `region` of ecr and ecr-public) find
// the rows through SettingsContains on the settings column of container_registries.
func TestQueryKeysFindRegistryRows(t *testing.T) {
	pool := dbtest.New(t)
	ctx := t.Context()
	for _, row := range []struct{ name, typ, ns, settings string }{
		{"gh-orgs", "github", "octo", `{"owner_kind":"orgs"}`},
		{"gh-users", "github", "me", `{"owner_kind":"users"}`},
		{"ecr-seoul", "ecr", "repo", `{"region":"ap-northeast-2"}`},
		{"ecr-pub-seoul", "ecr-public", "alias", `{"region":"ap-northeast-2"}`},
		{"ecr-virginia", "ecr", "repo2", `{"region":"us-east-1"}`},
		{"docker", "docker", "lib", `{}`},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO container_registries (url, registry_name, type, namespace, settings) VALUES ('https://r', $1, $2, $3, $4::jsonb)`,
			row.name, row.typ, row.ns, row.settings); err != nil {
			t.Fatal(err)
		}
	}
	reg := newRegistry(t)
	spec := registrySpec(t)
	cols := search.SettingsColumns{Name: schema.ContainerRegistriesType, Settings: schema.ContainerRegistriesSettings}
	find := func(name *entityext.Name, conds ...entityext.KeyValue) ([]string, error) {
		res, err := search.New(spec, registryScanner{}).Global(ctx, pool, search.Query{
			Columns: registryColumns(),
			Where:   search.SettingsContains(cols, search.SettingsFilter{Keys: reg, Name: name, Conds: conds}),
		})
		if err != nil {
			return nil, err
		}
		var out []string
		for _, it := range res.Items {
			out = append(out, it.Name)
		}
		slices.Sort(out)
		return out, nil
	}
	region := entityext.KeyValue{Key: "region", Value: entityext.StringValue("ap-northeast-2")}
	owner := entityext.KeyValue{Key: "owner_kind", Value: entityext.StringValue("orgs")}
	nameOf := func(n entityext.Name) *entityext.Name { return &n }

	for _, c := range []struct {
		name  string
		typ   *entityext.Name
		conds []entityext.KeyValue
		want  []string
	}{
		{"owner_kind of github", nameOf(containerregistry.NameGitHub), []entityext.KeyValue{owner}, []string{"gh-orgs"}},
		{"owner_kind without a type", nil, []entityext.KeyValue{owner}, []string{"gh-orgs"}},
		{"region of ecr", nameOf(containerregistry.NameECR), []entityext.KeyValue{region}, []string{"ecr-seoul"}},
		{"region without a type reaches ecr and ecr-public", nil, []entityext.KeyValue{region}, []string{"ecr-pub-seoul", "ecr-seoul"}},
	} {
		got, err := find(c.typ, c.conds...)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, %v, want %v", c.name, got, err, c.want)
		}
	}

	// A key the type does not declare is invalid input.
	_, err := find(nameOf(containerregistry.NameDocker), region)
	if err == nil {
		t.Fatal("docker accepted the region key")
	}
	var e *errcode.Error
	if !errors.As(err, &e) || e.Kind != errcode.InvalidInput {
		t.Errorf("err = %v, want InvalidInput", err)
	}
}
