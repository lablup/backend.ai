package migrate_test

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

// mainImage is an images row as main wrote it.
type mainImage struct {
	name, status, resources string
	labels                  string
}

// imagesBeforeTheSplit is a database before the split with one registry, the slot types cpu and
// mem, and the images.
func imagesBeforeTheSplit(t *testing.T, images []mainImage) (*sql.DB, map[string]string) {
	t.Helper()
	db := beforeRegistrySplit(t)
	registry := insertMainRegistry(t, db, mainRegistry{name: "r", typ: "docker", url: "https://r.example.com", project: ptr("a")})
	exec(t, db, `INSERT INTO public.resource_slot_types (slot_name, slot_type) VALUES ('cpu', 'count'), ('mem', 'bytes')`)
	ids := map[string]string{}
	for _, im := range images {
		labels, status := im.labels, im.status
		if labels == "" {
			labels = `{}`
		}
		if status == "" {
			status = "ALIVE"
		}
		err := db.QueryRowContext(t.Context(), `INSERT INTO public.images
			(name, image, registry, registry_id, architecture, config_digest, size_bytes, type, labels, resources, status)
			VALUES ($1, 'img', 'r', $2, 'x86_64', repeat('a', 72), 1, 'COMPUTE', $3::json, $4::jsonb, $5) RETURNING id`,
			im.name, registry, labels, im.resources, status).Scan(new(string))
		if err != nil {
			t.Fatal(err)
		}
		ids[im.name] = plain(t, db, `SELECT id::text FROM public.images WHERE name = $1`, im.name)
	}
	return db, ids
}

func TestImageStatusMovesToTheLifecycleColumns(t *testing.T) {
	t.Parallel()
	db, _ := imagesBeforeTheSplit(t, []mainImage{
		{name: "alive", status: "ALIVE", resources: `{}`},
		{name: "gone", status: "DELETED", resources: `{}`},
		{name: "purging", status: "PURGING", resources: `{}`},
		{name: "error", status: "PURGE_ERROR", resources: `{}`},
	})
	if err := migrate.Up(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	got := stringsOf(t, db, `SELECT name || ':' || state || ':' || (deleted_at IS NOT NULL)::text || ':' || (desired_state IS NOT NULL)::text FROM public.images ORDER BY name`)
	want := []string{"alive:ready:false:false", "error:purging:true:true", "gone:deleted:true:false", "purging:purging:true:true"}
	if !slices.Equal(got, want) {
		t.Errorf("rows = %v, want %v", got, want)
	}
	if n := count(t, db, `SELECT count(*) FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'images' AND column_name IN ('status', 'resources')`); n != 0 {
		t.Errorf("%d of the old columns are left", n)
	}
	if got := stringsOf(t, db, `SELECT label_overrides::text FROM public.images GROUP BY 1`); !slices.Equal(got, []string{"{}"}) {
		t.Errorf("label overrides = %v, want {}", got)
	}
}

func TestTheLabelsStayAsScanned(t *testing.T) {
	t.Parallel()
	db, _ := imagesBeforeTheSplit(t, []mainImage{{name: "i", resources: `{}`, labels: `{"ai.backend.service-ports": "jupyter:http:8080"}`}})
	if err := migrate.Up(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if got := plain(t, db, `SELECT labels ->> 'ai.backend.service-ports' FROM public.images`); got != "jupyter:http:8080" {
		t.Errorf("label = %q", got)
	}
}

func TestTheResourcesBecomeRowsOfTheLimitTable(t *testing.T) {
	t.Parallel()
	db, ids := imagesBeforeTheSplit(t, []mainImage{
		{name: "limits", resources: `{"cpu": {"min": "1", "max": "4"}, "mem": {"min": "1g", "max": null}}`},
		{name: "units", resources: `{"cpu": {"min": "0.5"}, "mem": {"min": "512 MiB", "max": "2g"}}`},
		{name: "grouped", resources: `{"mem": {"min": "2_048K", "max": "1 GiB"}}`},
		{name: "unknown-slot", resources: `{"cuda.shares": {"min": "0.5", "max": "1"}}`},
		{name: "empty", resources: `{}`},
		{name: "no-bound", resources: `{"cpu": {"min": null, "max": null}}`},
		{name: "exponent", resources: `{"cpu": {"min": "1E+2", "max": "1.5e3"}}`},
		{name: "rounded", resources: `{"cpu": {"min": "0.1234567"}}`},
	})
	if err := migrate.Up(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	limits := func(image string) []string {
		return stringsOf(t, db, `SELECT s.slot_name || ':' || COALESCE(l.min::text, '-') || ':' || COALESCE(l.max::text, '-')
			FROM public.image_resource_limits l JOIN public.resource_slot_types s ON s.id = l.resource_slot_type_id WHERE l.image_id = $1 ORDER BY 1`, ids[image])
	}
	for image, want := range map[string][]string{
		"limits":       {"cpu:1.000000:4.000000", "mem:1073741824.000000:-"},
		"units":        {"cpu:0.500000:-", "mem:536870912.000000:2147483648.000000"},
		"grouped":      {"mem:2097152.000000:1073741824.000000"},
		"unknown-slot": {"cuda.shares:0.500000:1.000000"},
		"empty":        nil,
		"no-bound":     nil,
		"exponent":     {"cpu:100.000000:1500.000000"},
		"rounded":      {"cpu:0.123457:-"},
	} {
		if got := limits(image); !slices.Equal(got, want) {
			t.Errorf("limits of %s = %v, want %v", image, got, want)
		}
	}
	// The slot type that was not there is disabled and a count; the slot types that were there stay as they were.
	// A slot type a later migration adds (cuda.mem) is not one of them.
	if got := stringsOf(t, db, `SELECT slot_name || ':' || slot_type || ':' || enabled::text FROM public.resource_slot_types
		WHERE slot_name IN ('cpu', 'mem', 'cuda.shares') ORDER BY 1`); !slices.Equal(got,
		[]string{"cpu:count:true", "cuda.shares:count:false", "mem:bytes:true"}) {
		t.Errorf("slot types = %v", got)
	}
	// The slot type that was added has a node, its own and govern rows and the global and the
	// public scopes owning and governing it.
	node := `FROM public.virtual_entities v JOIN public.resource_slot_types s ON v.entity_type = 'resource_slot_type' AND v.entity_id = s.id WHERE s.slot_name = 'cuda.shares'`
	if n := count(t, db, `SELECT count(*) `+node); n != 1 {
		t.Fatalf("nodes of the added slot type = %d, want 1", n)
	}
	if n := count(t, db, `SELECT count(*) FROM public.entity_memberships m JOIN public.virtual_entities v ON v.id = m.member_entity_id
		JOIN public.resource_slot_types s ON v.entity_type = 'resource_slot_type' AND v.entity_id = s.id
		WHERE s.slot_name = 'cuda.shares' AND NOT m.capped`); n != 3 {
		t.Errorf("memberships of the added slot type = %d, want 3 (self, global, public)", n)
	}
	if n := count(t, db, `SELECT count(*) FROM public.scope_bindings b JOIN public.virtual_entities v ON v.id = b.virtual_entity_id
		JOIN public.resource_slot_types s ON v.entity_type = 'resource_slot_type' AND v.entity_id = s.id
		WHERE s.slot_name = 'cuda.shares' AND b.permission_cap IS NULL`); n != 3 {
		t.Errorf("scope bindings of the added slot type = %d, want 3 (self, global, public)", n)
	}
	// The limits go with their image, and a slot type that has limits cannot go.
	if _, err := db.ExecContext(t.Context(), `DELETE FROM public.resource_slot_types WHERE slot_name = 'cpu'`); err == nil {
		t.Error("a slot type with limits was deleted")
	}
	exec(t, db, `DELETE FROM public.images WHERE name = 'limits'`)
	if n := count(t, db, `SELECT count(*) FROM public.image_resource_limits`); n != 6 {
		t.Errorf("limits after deleting an image = %d, want 6", n)
	}
}

func TestAResourceValueThatIsNotANumberFailsTheMigrationNamingTheImage(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		resources string
		words     []string
	}{
		"not a number":     {`{"cpu": {"min": "many"}}`, []string{"bad", "cpu", "many"}},
		"unit not known":   {`{"mem": {"min": "1q"}}`, []string{"bad", "mem", "1q"}},
		"does not fit":     {`{"mem": {"min": "1e"}}`, []string{"bad", "mem", "1e"}},
		"min above max":    {`{"cpu": {"min": "4", "max": "1"}}`, []string{"bad", "cpu", "min above its max"}},
		"not an object":    {`{"cpu": "1"}`, []string{"bad", "cpu", "not a JSON object"}},
		"slot name length": {fmt.Sprintf(`{"%s": {"min": "1"}}`, strings.Repeat("x", 65)), []string{"bad", "slot name"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db, _ := imagesBeforeTheSplit(t, []mainImage{{name: "good", resources: `{"cpu": {"min": "1"}}`}, {name: "bad", resources: c.resources}})
			err := migrate.Up(t.Context(), db)
			if err == nil {
				t.Fatal("the migration passed")
			}
			for _, w := range c.words {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not say %q", err, w)
				}
			}
			if n := count(t, db, `SELECT count(*) FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'images' AND column_name = 'resources'`); n != 1 {
				t.Error("the failed migration dropped the resources column")
			}
		})
	}
}

func TestTheAliasesKeepTheirImagesAndLoseTheNullOnes(t *testing.T) {
	t.Parallel()
	db, ids := imagesBeforeTheSplit(t, []mainImage{{name: "i", resources: `{}`}})
	exec(t, db, `INSERT INTO public.image_aliases (alias, image) VALUES ('short', $1), (NULL, $1), (repeat('a', 256), $1)`, ids["i"])
	if err := migrate.Up(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if got := stringsOf(t, db, `SELECT length(alias)::text || ':' || (image_id = $1)::text FROM public.image_aliases ORDER BY 1`, ids["i"]); !slices.Equal(got, []string{"256:true", "5:true"}) {
		t.Errorf("aliases = %v", got)
	}
	for name, q := range map[string]string{
		"an alias that is NULL":      `INSERT INTO public.image_aliases (alias, image_id) VALUES (NULL, (SELECT id FROM public.images LIMIT 1))`,
		"an alias of 257 characters": `INSERT INTO public.image_aliases (alias, image_id) VALUES (repeat('b', 257), (SELECT id FROM public.images LIMIT 1))`,
		"an alias that is taken":     `INSERT INTO public.image_aliases (alias, image_id) VALUES ('short', (SELECT id FROM public.images LIMIT 1))`,
		"an image that is not there": `INSERT INTO public.image_aliases (alias, image_id) VALUES ('x', gen_random_uuid())`,
	} {
		if _, err := db.ExecContext(t.Context(), q); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	exec(t, db, `DELETE FROM public.images`)
	if n := count(t, db, `SELECT count(*) FROM public.image_aliases`); n != 0 {
		t.Errorf("aliases after the image is gone = %d, want 0", n)
	}
}

func TestAnAliasOver256CharactersFailsTheMigrationNamingIt(t *testing.T) {
	t.Parallel()
	db, ids := imagesBeforeTheSplit(t, []mainImage{{name: "i", resources: `{}`}})
	exec(t, db, `INSERT INTO public.image_aliases (alias, image) VALUES (repeat('a', 257), $1)`, ids["i"])
	err := migrate.Up(t.Context(), db)
	if err == nil || !strings.Contains(err.Error(), "257 characters") || !strings.Contains(err.Error(), ids["i"]) {
		t.Fatalf("err = %v, want one naming the 257 characters and the image", err)
	}
}

func TestTheImageLifecycleChecks(t *testing.T) {
	t.Parallel()
	db, _ := imagesBeforeTheSplit(t, []mainImage{{name: "i", resources: `{}`}})
	if err := migrate.Up(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	for name, q := range map[string]string{
		"a state that does not exist":             `UPDATE public.images SET state = 'archived'`,
		"a ready image with a deletion time":      `UPDATE public.images SET deleted_at = now()`,
		"a deleted image without a deletion time": `UPDATE public.images SET state = 'deleted'`,
		"a request that is not a purge":           `UPDATE public.images SET state = 'deleted', deleted_at = now(), desired_state = 'ready'`,
		"a purge request on a ready image":        `UPDATE public.images SET desired_state = 'purged'`,
		"label overrides that are not an object":  `UPDATE public.images SET label_overrides = '[]'`,
		"a limit with no bound":                   `INSERT INTO public.image_resource_limits (image_id, resource_slot_type_id) SELECT i.id, s.id FROM public.images i, public.resource_slot_types s LIMIT 1`,
		"a limit with a min above its max":        `INSERT INTO public.image_resource_limits (image_id, resource_slot_type_id, min, max) SELECT i.id, s.id, 2, 1 FROM public.images i, public.resource_slot_types s LIMIT 1`,
	} {
		if _, err := db.ExecContext(t.Context(), q); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	// A request of an owner purge writes the state, the request and the deletion time in one update.
	exec(t, db, `UPDATE public.images SET state = 'purging', desired_state = 'purged', deleted_at = now()`)
	exec(t, db, `UPDATE public.images SET state = 'deleted', desired_state = NULL`)
	exec(t, db, `UPDATE public.images SET desired_state = 'purged'`)
	exec(t, db, `UPDATE public.images SET label_overrides = '{"ai.backend.service-ports": null}'`)
}

func TestTheImageIndexes(t *testing.T) {
	t.Parallel()
	db := openEmpty(t)
	if err := migrate.Up(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	got := stringsOf(t, db, `SELECT indexdef FROM pg_indexes WHERE schemaname = 'public' AND tablename IN ('images', 'image_aliases', 'image_resource_limits') ORDER BY indexname`)
	for _, want := range []string{
		"ix_images_created_at ON public.images USING btree (created_at, id)",
		"ix_images_updated_at ON public.images USING btree (updated_at, id)",
		"ix_images_last_used_at ON public.images USING btree (last_used_at, id)",
		"ix_images_desired_state ON public.images USING btree (id) WHERE (desired_state IS NOT NULL)",
		"ix_images_namespace_id ON public.images USING btree (namespace_id)",
		"ix_images_name ON public.images",
		"ix_images_image ON public.images",
		"ix_images_registry ON public.images",
		"ix_images_architecture ON public.images",
		"ix_images_creator_id ON public.images",
		"ix_image_aliases_image_id ON public.image_aliases USING btree (image_id)",
		"ix_image_aliases_alias ON public.image_aliases USING btree (alias)",
		"ix_image_resource_limits_resource_slot_type_id ON public.image_resource_limits USING btree (resource_slot_type_id)",
	} {
		if !slices.ContainsFunc(got, func(d string) bool { return strings.Contains(d, want) }) {
			t.Errorf("no index %q in %v", want, got)
		}
	}
	if !slices.ContainsFunc(got, func(d string) bool {
		return strings.Contains(d, "UNIQUE") && strings.Contains(d, "ix_image_aliases_alias")
	}) {
		t.Error("the alias index is not unique")
	}
	if n := count(t, db, `SELECT count(*) FROM pg_constraint WHERE conrelid = 'public.images'::regclass AND contype = 'u'
		AND pg_get_constraintdef(oid) = 'UNIQUE (registry, project, name, tag, architecture)'`); n != 1 {
		t.Errorf("the unique key of the image address = %d, want 1", n)
	}
	if n := count(t, db, `SELECT count(*) FROM pg_constraint WHERE conrelid = 'public.images'::regclass AND contype = 'f'
		AND pg_get_constraintdef(oid) LIKE '%container_registry_namespaces(id) ON DELETE RESTRICT'`); n != 1 {
		t.Errorf("the foreign key of the namespace = %d, want 1", n)
	}
}
