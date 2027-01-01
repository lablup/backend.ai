package migrate_test

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
)

const recipeFrontendsStep = "recipe_ingress_frontends"

// recipeSettings are the common settings of a recipe and those of its configurations.
type recipeSettings struct {
	common         string
	configurations []string
}

// openRecipes is a database before the step with one deployment recipe for each of the common
// settings and the settings of its configuration.
func openRecipes(t *testing.T) (*sql.DB, *[]string) {
	t.Helper()
	pool := migrationtest.NewFrom(t, migrationFiles(t, recipeFrontendsStep, false))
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
	for i, configuration := range c.configurations {
		mustExec(t, db, `INSERT INTO public.recipe_configurations (revision_id, name, rank, settings, device_condition)
			VALUES ($1, $2, $3, $4, 'cpu')`, revision, fmt.Sprintf("c%d", i+1), i+1, configuration)
	}
	return id
}

// recipeFrontends is the common settings, those of the configurations and the references of a
// recipe, whose groups are told by their purpose.
func recipeFrontends(t *testing.T, db *sql.DB, name string) string {
	t.Helper()
	return queryText(t, db, `SELECT v.common_settings::text || ' ' || (
			SELECT string_agg(c.settings::text, ' ' ORDER BY c.rank) FROM public.recipe_configurations c WHERE c.revision_id = v.id
		) || ' ' || coalesce((
			SELECT string_agg(coalesce(c.name, 'common') || ':' || g.purpose, ',' ORDER BY c.rank NULLS FIRST)
			FROM public.recipe_references f
			LEFT JOIN public.recipe_configurations c ON c.id = f.configuration_id
			JOIN public.ingress_gateway_groups g ON g.id = f.ingress_gateway_group_id AND g.is_default
			WHERE f.revision_id = v.id AND f.location = 'ingressFrontends.0.ingressGatewayGroupId'), 'none')
		FROM public.recipes r
		JOIN public.recipe_revisions v ON v.recipe_id = r.id
		WHERE r.name = '`+name+`'`)
}

// portsOf writes the ports of a revision that has port 9000 with the protocol.
func portsOf(protocol string) string {
	return `"initialRevision": {"ports": [{"port": 9000, "protocol": "` + protocol + `"}]}`
}

// A routePort becomes an item of that port in the default authenticated group, or an empty list
// where the ports have it with another protocol than HTTP or PREOPEN; a recipe without one stays without a
// list, and a second run changes nothing.
func TestMigration0151RecipeFrontendsAreMadeFromTheRoutePort(t *testing.T) {
	t.Parallel()
	const (
		item   = `"ingressFrontends": [{"targetPort": 9000}]`
		empty  = `"ingressFrontends": []`
		routed = `{"routePort": 9000}`
	)
	tcp, http := portsOf("TCP"), portsOf("HTTP")
	cases := map[string]struct {
		before recipeSettings
		want   []string
		refs   string
	}{
		"routed": {
			recipeSettings{`{"routePort": 9000, "replicaCount": 2}`, []string{`{"routePort": 8000}`}},
			[]string{`{"replicaCount": 2, ` + item + `}`, `{"ingressFrontends": [{"targetPort": 8000}]}`},
			"common:authenticated,c1:authenticated",
		},
		"plain": {recipeSettings{`{"replicaCount": 2}`, []string{`{}`}}, []string{`{"replicaCount": 2}`, `{}`}, "none"},
		"http": {
			recipeSettings{`{"routePort": 9000, ` + http + `}`, []string{`{}`}},
			[]string{`{` + item + `, ` + http + `}`, `{}`},
			"common:authenticated",
		},
		"tcp": {
			recipeSettings{`{"routePort": 9000, ` + tcp + `}`, []string{`{}`}},
			[]string{`{` + tcp + `, ` + empty + `}`, `{}`},
			"none",
		},
		"preopen": {
			recipeSettings{`{"routePort": 9000}`, []string{`{` + portsOf("PREOPEN") + `}`}},
			[]string{`{` + item + `}`, `{` + portsOf("PREOPEN") + `}`},
			"common:authenticated",
		},
		"mixed": {
			recipeSettings{`{"routePort": 9000, ` + http + `}`, []string{`{}`, `{` + tcp + `}`}},
			[]string{`{` + item + `, ` + http + `}`, `{}`, `{` + tcp + `, ` + empty + `}`},
			"common:authenticated",
		},
		"mixed-closed-common": {
			recipeSettings{`{"routePort": 9000, ` + tcp + `}`, []string{`{` + http + `}`, `{}`}},
			[]string{`{` + tcp + `, ` + empty + `}`, `{` + item + `, ` + http + `}`, `{}`},
			"c1:authenticated",
		},
		"own-port": {
			recipeSettings{`{` + tcp + `}`, []string{routed, `{}`}},
			[]string{`{` + tcp + `}`, `{` + empty + `}`, `{}`},
			"none",
		},
		"a-port-not-listed": {
			recipeSettings{`{"routePort": 7000, ` + tcp + `}`, []string{`{}`}},
			[]string{`{` + tcp + `, "ingressFrontends": [{"targetPort": 7000}]}`, `{}`},
			"common:authenticated",
		},
	}
	db, notices := openRecipes(t)
	for name, c := range cases {
		addRecipe(t, db, name, c.before)
	}

	mustUpThrough(t, db, recipeFrontendsStep)
	mustUpThrough(t, db, recipeFrontendsStep)

	for name, c := range cases {
		var want string
		err := db.QueryRowContext(t.Context(), `SELECT string_agg(j::jsonb::text, ' ' ORDER BY n) FROM unnest($1::text[]) WITH ORDINALITY AS u(j, n)`,
			c.want).Scan(&want)
		if err != nil {
			t.Fatal(err)
		}
		want += " " + c.refs
		if got := recipeFrontends(t, db, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	const notice = "8 recipes hold ingressFrontends instead of routePort, 4 of them with an empty list as the port is not HTTP or preopen"
	if !slices.Contains(*notices, notice) {
		t.Errorf("notices = %q, want %q", *notices, notice)
	}
}

// With no default authenticated group a recipe whose routePort becomes an item stops the file,
// which changes nothing; one without, or with an empty list, does not.
func TestMigration0151RecipeFrontendsWithNoDefaultGroup(t *testing.T) {
	t.Parallel()
	db, _ := openRecipes(t)
	mustExec(t, db, `UPDATE public.ingress_gateway_groups SET is_default = false`)
	routed := addRecipe(t, db, "routed", recipeSettings{`{}`, []string{`{"routePort": 8000}`}})
	plain := addRecipe(t, db, "plain", recipeSettings{`{}`, []string{`{}`}})
	closed := addRecipe(t, db, "closed", recipeSettings{`{"routePort": 9000, ` + portsOf("TCP") + `}`, []string{`{}`}})

	err := upThrough(t, db, recipeFrontendsStep)
	if err == nil || !strings.Contains(err.Error(), routed) || strings.Contains(err.Error(), plain) ||
		strings.Contains(err.Error(), closed) {
		t.Fatalf("err = %v", err)
	}
	if got := queryText(t, db, `SELECT string_agg(settings::text, ' ') FROM public.recipe_configurations WHERE settings <> '{}'`); got != `{"routePort": 8000}` {
		t.Errorf("settings = %q", got)
	}
	mustExec(t, db, `UPDATE public.recipe_configurations SET settings = '{}'`)
	mustUpThrough(t, db, recipeFrontendsStep)
}
