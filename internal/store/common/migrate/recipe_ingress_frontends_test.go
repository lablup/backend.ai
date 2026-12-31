package migrate_test

import (
	"database/sql"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest"
)

const recipeFrontendsStep = "recipe_ingress_frontends"

// recipeSettings are the common settings of a recipe and those of its configuration.
type recipeSettings struct{ common, configuration string }

// openRecipes is a database before the step with one deployment recipe for each of the common
// settings and the settings of its configuration.
func openRecipes(t *testing.T) (*sql.DB, *[]string) {
	t.Helper()
	pool := dbtest.NewFrom(t, migrationFiles(t, recipeFrontendsStep, false))
	notices := new([]string)
	cfg := pool.Config().ConnConfig.Copy()
	cfg.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) { *notices = append(*notices, n.Message) }
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	return db, notices
}

func addRecipe(t *testing.T, db *sql.DB, name string, c recipeSettings) string {
	t.Helper()
	id := queryID(t, db, `INSERT INTO public.recipes (name, kind, scope_type, state) VALUES ($1, 'deployment', 'public', 'ready')
		RETURNING id`, name)
	revision := queryID(t, db, `INSERT INTO public.recipe_revisions (recipe_id, number, common_settings) VALUES ($1, 1, $2) RETURNING id`,
		id, c.common)
	mustExec(t, db, `INSERT INTO public.recipe_configurations (revision_id, name, rank, settings, device_condition)
		VALUES ($1, 'c', 1, $2, 'cpu')`, revision, c.configuration)
	return id
}

// recipeFrontends is the common settings, those of the configuration and the references of a
// recipe, whose groups are told by their purpose.
func recipeFrontends(t *testing.T, db *sql.DB, name string) string {
	t.Helper()
	return queryText(t, db, `SELECT v.common_settings::text || ' ' || c.settings::text || ' ' || coalesce((
			SELECT string_agg(f.location || ':' || g.purpose, ',' ORDER BY f.configuration_id NULLS FIRST)
			FROM public.recipe_references f
			JOIN public.ingress_gateway_groups g ON g.id = f.ingress_gateway_group_id AND g.is_default
			WHERE f.revision_id = v.id), 'none')
		FROM public.recipes r
		JOIN public.recipe_revisions v ON v.recipe_id = r.id
		JOIN public.recipe_configurations c ON c.revision_id = v.id
		WHERE r.name = '`+name+`'`)
}

// A routePort becomes an item of that port in the default authenticated group; a recipe without
// one stays without a list, and a second run changes nothing.
func TestRecipeFrontendsAreMadeFromTheRoutePort(t *testing.T) {
	t.Parallel()
	db, notices := openRecipes(t)
	addRecipe(t, db, "routed", recipeSettings{`{"routePort": 9000, "replicaCount": 2}`, `{"routePort": 8000}`})
	addRecipe(t, db, "plain", recipeSettings{`{"replicaCount": 2}`, `{}`})

	mustUpThrough(t, db, recipeFrontendsStep)
	mustUpThrough(t, db, recipeFrontendsStep)

	const item = "ingressFrontends.0.ingressGatewayGroupId:authenticated"
	want := map[string]string{
		"routed": `{"replicaCount": 2, "ingressFrontends": [{"targetPort": 9000}]} {"ingressFrontends": [{"targetPort": 8000}]} ` +
			item + "," + item,
		"plain": `{"replicaCount": 2} {} none`,
	}
	for name, w := range want {
		if got := recipeFrontends(t, db, name); got != w {
			t.Errorf("%s = %q, want %q", name, got, w)
		}
	}
	const notice = "1 recipes hold an ingress frontend of the default authenticated group instead of routePort"
	if !slices.Contains(*notices, notice) {
		t.Errorf("notices = %q, want %q", *notices, notice)
	}
}

// With no default authenticated group a recipe with a routePort stops the file, which changes
// nothing; one without does not.
func TestRecipeFrontendsWithNoDefaultGroup(t *testing.T) {
	t.Parallel()
	db, _ := openRecipes(t)
	mustExec(t, db, `UPDATE public.ingress_gateway_groups SET is_default = false`)
	routed := addRecipe(t, db, "routed", recipeSettings{`{}`, `{"routePort": 8000}`})
	plain := addRecipe(t, db, "plain", recipeSettings{`{}`, `{}`})

	err := upThrough(t, db, recipeFrontendsStep)
	if err == nil || !strings.Contains(err.Error(), routed) || strings.Contains(err.Error(), plain) {
		t.Fatalf("err = %v", err)
	}
	if got := queryText(t, db, `SELECT settings::text FROM public.recipe_configurations WHERE settings <> '{}'`); got != `{"routePort": 8000}` {
		t.Errorf("settings = %q", got)
	}
	mustExec(t, db, `UPDATE public.ingress_gateway_groups SET is_default = true WHERE purpose = 'authenticated'`)
	mustUpThrough(t, db, recipeFrontendsStep)
}
