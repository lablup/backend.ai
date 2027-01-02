package devicemodelstore_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/devicemodel"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
)

// refs is the rows that refer to device models in a test.
type refs struct {
	e    *env
	fix  *sessionstoretest.Fixture
	node uuid.UUID
}

func newRefs(t *testing.T, e *env) *refs {
	t.Helper()
	fix := sessionstoretest.NewFixture(t, e.pool)
	return &refs{e: e, fix: fix, node: fix.Agent(fix.Group("g")).UUID()}
}

func (r *refs) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := r.e.pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (r *refs) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := r.e.pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func (r *refs) name(t *testing.T, id devicemodelentity.DeviceModelID, name string) {
	t.Helper()
	r.exec(t, `INSERT INTO device_model_names (driver, model_name, memory, device_model_id)
		SELECT 'gpu.nvidia.com', $2::text, memory, id FROM device_models WHERE id = $1`, id.UUID(), name)
}

func (r *refs) device(t *testing.T, id devicemodelentity.DeviceModelID) uuid.UUID {
	t.Helper()
	var device uuid.UUID
	if err := r.e.pool.QueryRow(t.Context(), `INSERT INTO agent_devices (agent_id, device_model_id, driver, pool, device_name, memory)
		SELECT $1, id, 'gpu.nvidia.com', 'node', gen_random_uuid()::text, memory FROM device_models WHERE id = $2 RETURNING id`,
		r.node, id.UUID()).Scan(&device); err != nil {
		t.Fatal(err)
	}
	return device
}

// kernel adds a kernel of the state placed on the device model.
func (r *refs) kernel(t *testing.T, id devicemodelentity.DeviceModelID, state string) uuid.UUID {
	t.Helper()
	domain := r.fix.Domain()
	session := r.fix.Session(sessionstoretest.SessionSpec{Project: r.fix.Project(domain), User: r.fix.User(domain), Group: r.fix.Group("k")})
	kernel, _ := r.fix.Kernel(sessionstoretest.KernelSpec{Session: session, State: state})
	r.exec(t, `UPDATE kernels SET device_model_id = m.id, device_memory = m.memory FROM device_models m WHERE m.id = $2 AND kernels.id = $1`, kernel, id.UUID())
	return kernel
}

func (r *refs) got(t *testing.T, kernel, device uuid.UUID) {
	t.Helper()
	r.exec(t, `INSERT INTO kernel_devices (kernel_id, agent_device_id, memory) SELECT $1, id, memory FROM agent_devices WHERE id = $2`, kernel, device)
}

// group adds a kernel group that requests the device model.
func (r *refs) group(t *testing.T, id devicemodelentity.DeviceModelID) {
	t.Helper()
	domain := r.fix.Domain()
	session := r.fix.Session(sessionstoretest.SessionSpec{Project: r.fix.Project(domain), User: r.fix.User(domain), Group: r.fix.Group("kg")})
	_, group := r.fix.Kernel(sessionstoretest.KernelSpec{Session: session, State: "pending"})
	r.exec(t, `UPDATE kernel_groups SET device_model_id = $2 WHERE id = $1`, group, id.UUID())
}

// deployment adds a deployment and returns its id.
func (r *refs) deployment(t *testing.T) uuid.UUID {
	t.Helper()
	domain := r.fix.Domain()
	var id uuid.UUID
	if err := r.e.pool.QueryRow(t.Context(), `INSERT INTO deployments (name, domain_id, project_id, resource_group_id, owner_id,
		desired_state, state, state_changed_at, replica_count, updated_at)
		VALUES (gen_random_uuid()::text, $1, $2, $3, $4, 'ready', 'ready', now(), 1, now()) RETURNING id`,
		domain, r.fix.Project(domain), r.fix.Group("dep"), r.fix.User(domain)).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// revision adds a revision of a deployment that asks for the device model.
func (r *refs) revision(t *testing.T, id devicemodelentity.DeviceModelID) {
	t.Helper()
	r.exec(t, `INSERT INTO deployment_revisions (deployment_id, revision_number, termination_grace_period, device_model_id)
		VALUES ($1, 1, 0, $2)`, r.deployment(t), id.UUID())
}

// modelRevision adds a model revision that asks for the device model.
func (r *refs) modelRevision(t *testing.T, id devicemodelentity.DeviceModelID) {
	t.Helper()
	deployment := r.deployment(t)
	r.exec(t, `INSERT INTO model_deployments (id) VALUES ($1)`, deployment)
	r.exec(t, `INSERT INTO model_revisions (model_deployment_id, revision_number, device_model_id) VALUES ($1, 1, $2)`, deployment, id.UUID())
}

// referrers are the tables with a foreign key to device_models and how a test adds a row of
// each that refers to a device model. A new foreign key has no entry here, so
// TestMergeMovesEveryReference fails until the merge moves it.
func referrers() map[string]func(*refs, *testing.T, devicemodelentity.DeviceModelID) {
	return map[string]func(*refs, *testing.T, devicemodelentity.DeviceModelID){
		"device_model_names":   func(r *refs, t *testing.T, id devicemodelentity.DeviceModelID) { r.name(t, id, "A100-"+id.String()) },
		"kernel_groups":        func(r *refs, t *testing.T, id devicemodelentity.DeviceModelID) { r.group(t, id) },
		"agent_devices":        func(r *refs, t *testing.T, id devicemodelentity.DeviceModelID) { r.device(t, id) },
		"deployment_revisions": func(r *refs, t *testing.T, id devicemodelentity.DeviceModelID) { r.revision(t, id) },
		"model_revisions":      func(r *refs, t *testing.T, id devicemodelentity.DeviceModelID) { r.modelRevision(t, id) },
		"kernels": func(r *refs, t *testing.T, id devicemodelentity.DeviceModelID) {
			r.kernel(t, id, "terminated")
		},
		"recipe_device_supports": func(r *refs, t *testing.T, id devicemodelentity.DeviceModelID) {
			r.exec(t, `WITH r AS (INSERT INTO recipes (name, kind, scope_type) VALUES ($1::text, 'session', 'public') RETURNING id),
				v AS (INSERT INTO recipe_revisions (recipe_id, number) SELECT id, 1 FROM r RETURNING id)
				INSERT INTO recipe_device_supports (revision_id, device_model_id, status, reason) SELECT id, $2, 'unsupported', 'x' FROM v`,
				"r-"+id.String(), id.UUID())
		},
	}
}

func TestMergeMovesEveryReference(t *testing.T) {
	e := newEnv(t)
	r := newRefs(t, e)
	target := e.add(t, deviceModelRow{name: "H100", memory: 100})
	source := e.add(t, deviceModelRow{name: "H100 other", memory: 100})

	rows, err := e.pool.Query(t.Context(), `SELECT DISTINCT conrelid::regclass::text FROM pg_constraint WHERE contype = 'f' AND confrelid = 'device_models'::regclass`)
	if err != nil {
		t.Fatal(err)
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	add := referrers()
	for _, table := range tables {
		if add[table] == nil {
			t.Fatalf("%s refers to device_models: move it in Merge and add it to referrers", table)
		}
		add[table](r, t, source)
	}

	got, err := e.store.Merge(e.admin, devicemodel.MergeInput{TargetID: target, SourceID: source})
	if err != nil || got.ID != target || got.DisplayName != "H100" {
		t.Fatalf("Merge = %+v, %v", got, err)
	}
	for end, id := range map[string]devicemodelentity.DeviceModelID{"target": target, "source": source} {
		if n := r.count(t, `SELECT count(*) FROM audit_logs WHERE entity_type = 'device_model' AND entity_id = $1`, id.UUID()); n != 1 {
			t.Errorf("audit records of the %s = %d, want 1", end, n)
		}
	}
	for _, table := range tables {
		if n := r.count(t, `SELECT count(*) FROM `+table+` WHERE device_model_id = $1`, target.UUID()); n != 1 {
			t.Errorf("%s rows of the target = %d, want 1", table, n)
		}
	}
	if _, err := e.store.Get(e.admin, source); !errors.Is(err, errcode.NotFound) {
		t.Errorf("Get of the source = %v, want NotFound", err)
	}
	// The name the source had resolves to the target, so a report of it makes no new model.
	if n := r.count(t, `SELECT count(*) FROM device_model_names WHERE model_name = $1 AND memory = 100 AND device_model_id = $2`,
		"A100-"+source.String(), target.UUID()); n != 1 {
		t.Errorf("name of the source = %d rows on the target, want 1", n)
	}
	if n := r.count(t, `SELECT count(*) FROM virtual_entities WHERE entity_id = $1`, source.UUID()); n != 0 {
		t.Errorf("graph nodes of the source = %d, want 0", n)
	}
}

func TestMergeKeepsOneRecipeDeviceSupport(t *testing.T) {
	const (
		none        = ""
		unverified  = "unverified"
		verified    = "verified"
		unsupported = "unsupported"
	)
	cases := map[string]struct {
		target, source, want string
	}{
		"one configuration":                   {target: verified, source: unverified, want: verified},
		"both unsupported":                    {target: unsupported, source: unsupported, want: unsupported},
		"target assigned, source unsupported": {target: unverified, source: unsupported, want: unverified},
		"target unsupported, source assigned": {target: unsupported, source: verified, want: verified},
		"only the source":                     {target: none, source: verified, want: verified},
	}
	e := newEnv(t)
	r := newRefs(t, e)
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			target := e.add(t, deviceModelRow{name: name + " target", memory: 100})
			source := e.add(t, deviceModelRow{name: name + " source", memory: 100})
			recipe, revision, configuration := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
			r.exec(t, `INSERT INTO recipes (id, name, kind, scope_type) VALUES ($1, $2::text, 'session', 'public')`, recipe, name)
			r.exec(t, `INSERT INTO recipe_revisions (id, recipe_id, number) VALUES ($1, $2, 1)`, revision, recipe)
			r.exec(t, `INSERT INTO recipe_configurations (id, revision_id, name, rank, device_condition) VALUES ($1, $2, 'c', 1, 'named')`, configuration, revision)
			support := func(device devicemodelentity.DeviceModelID, status string) {
				if status == none {
					return
				}
				r.exec(t, `INSERT INTO recipe_device_supports (revision_id, configuration_id, device_model_id, status, reason, verified_at)
					VALUES ($1, CASE WHEN $4::text <> 'unsupported' THEN $2::uuid END, $3, $4::text, $5::text,
						CASE WHEN $4::text = 'verified' THEN now() END)`,
					revision, configuration, device.UUID(), status, device.String())
			}
			support(target, c.target)
			support(source, c.source)

			if _, err := e.store.Merge(e.admin, devicemodel.MergeInput{TargetID: target, SourceID: source}); err != nil {
				t.Fatal(err)
			}
			// The reason names the device model the row was added with: the target keeps its row.
			kept := target
			if c.target == none || (c.target == unsupported && c.source != unsupported) {
				kept = source
			}
			if n := r.count(t, `SELECT count(*) FROM recipe_device_supports WHERE revision_id = $1`, revision); n != 1 {
				t.Fatalf("supports = %d, want 1", n)
			}
			if n := r.count(t, `SELECT count(*) FROM recipe_device_supports WHERE revision_id = $1
				AND device_model_id = $2 AND status = $3 AND reason = $4`, revision, target.UUID(), c.want, kept.String()); n != 1 {
				t.Errorf("support of the target with status %s from %s = %d rows, want 1", c.want, kept, n)
			}
		})
	}
}

func TestMergeRefusals(t *testing.T) {
	e := newEnv(t)
	r := newRefs(t, e)
	a := e.add(t, deviceModelRow{name: "A", memory: 100})
	b := e.add(t, deviceModelRow{name: "B", memory: 100})
	other := e.add(t, deviceModelRow{name: "C", memory: 200})

	for name, in := range map[string]devicemodel.MergeInput{
		"different memory": {TargetID: a, SourceID: other},
		"itself":           {TargetID: a, SourceID: a},
	} {
		if _, err := e.store.Merge(e.admin, in); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s = %v, want InvalidInput", name, err)
		}
	}

	waiting := r.kernel(t, b, "pending")
	for name, in := range map[string]devicemodel.MergeInput{
		"source waits": {TargetID: a, SourceID: b},
		"target waits": {TargetID: b, SourceID: a},
	} {
		if _, err := e.store.Merge(e.admin, in); !errors.Is(err, errcode.Conflict) {
			t.Errorf("%s = %v, want Conflict", name, err)
		}
	}
	// A kernel with a recorded device does not wait.
	r.got(t, waiting, r.device(t, b))
	if _, err := e.store.Merge(e.admin, devicemodel.MergeInput{TargetID: a, SourceID: b}); err != nil {
		t.Errorf("Merge with a recorded kernel = %v", err)
	}
}

func TestPurge(t *testing.T) {
	e := newEnv(t)
	r := newRefs(t, e)
	onNode := e.add(t, deviceModelRow{name: "A", memory: 100})
	onKernel := e.add(t, deviceModelRow{name: "B", memory: 100})
	free := e.add(t, deviceModelRow{name: "C", memory: 100})
	r.device(t, onNode)
	r.kernel(t, onKernel, "terminated")
	requested := e.add(t, deviceModelRow{name: "D", memory: 100})
	r.group(t, requested)
	revised, modelRevised := e.add(t, deviceModelRow{name: "E", memory: 100}), e.add(t, deviceModelRow{name: "F", memory: 100})
	r.revision(t, revised)
	r.modelRevision(t, modelRevised)
	r.name(t, free, "C")

	for name, id := range map[string]devicemodelentity.DeviceModelID{"node device": onNode, "kernel": onKernel, "kernel group": requested, "revision": revised, "model revision": modelRevised} {
		if _, err := e.store.Purge(e.admin, id); !errors.Is(err, errcode.Conflict) {
			t.Errorf("Purge of a model of a %s = %v, want Conflict", name, err)
		}
	}
	got, err := e.store.Purge(e.admin, free)
	if err != nil || got.ID != free || got.DisplayName != "C" {
		t.Fatalf("Purge = %+v, %v", got, err)
	}
	if n := r.count(t, `SELECT count(*) FROM device_model_names WHERE model_name = 'C'`); n != 0 {
		t.Errorf("names = %d, want 0", n)
	}
	if n := r.count(t, `SELECT count(*) FROM virtual_entities WHERE entity_id = $1`, free.UUID()); n != 0 {
		t.Errorf("graph nodes = %d, want 0", n)
	}
}

// A purge is not refused for the recipes that refer to the device model: its supports go, in
// every revision, and the configuration that named it stays.
func TestPurgeDeletesRecipeDeviceSupports(t *testing.T) {
	e := newEnv(t)
	r := newRefs(t, e)
	id := e.add(t, deviceModelRow{name: "A", memory: 100})
	recipe, first, second, configuration := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	r.exec(t, `INSERT INTO recipes (id, name, kind, scope_type) VALUES ($1, 'r', 'session', 'public')`, recipe)
	r.exec(t, `INSERT INTO recipe_revisions (id, recipe_id, number) VALUES ($1, $3, 1), ($2, $3, 2)`, first, second, recipe)
	r.exec(t, `INSERT INTO recipe_configurations (id, revision_id, name, rank, device_condition) VALUES ($1, $2, 'c', 1, 'named')`, configuration, first)
	r.exec(t, `INSERT INTO recipe_device_supports (revision_id, configuration_id, device_model_id, status, verified_at)
		VALUES ($1, $2, $3, 'verified', now())`, first, configuration, id.UUID())
	r.exec(t, `INSERT INTO recipe_device_supports (revision_id, device_model_id, status, reason) VALUES ($1, $2, 'unsupported', 'x')`,
		second, id.UUID())

	if _, err := e.store.Purge(e.admin, id); err != nil {
		t.Fatal(err)
	}
	if n := r.count(t, `SELECT count(*) FROM recipe_device_supports`); n != 0 {
		t.Errorf("supports = %d, want 0", n)
	}
	if n := r.count(t, `SELECT count(*) FROM recipe_configurations WHERE id = $1 AND device_condition = 'named'`, configuration); n != 1 {
		t.Errorf("configurations = %d, want 1", n)
	}
}

func TestUpdate(t *testing.T) {
	e := newEnv(t)
	vendor, generation := "nvidia", "Hopper"
	id := e.add(t, deviceModelRow{vendor: &vendor, generation: &generation, name: "H100", memory: 100})

	name := "H100 80GB"
	got, err := e.store.Update(e.admin, id, devicemodel.UpdateInput{DisplayName: &name, Vendor: patch.Set("NVIDIA")})
	if err != nil || got.DisplayName != name || got.Vendor == nil || *got.Vendor != "NVIDIA" ||
		got.Generation == nil || *got.Generation != generation || got.Memory != "100" {
		t.Fatalf("Update = %+v, %v", got, err)
	}
	got, err = e.store.Update(e.admin, id, devicemodel.UpdateInput{Vendor: patch.Null[string](), Generation: patch.Null[string]()})
	if err != nil || got.DisplayName != name || got.Vendor != nil || got.Generation != nil {
		t.Errorf("Update that clears = %+v, %v", got, err)
	}
}

func TestWritesNeedASuperadmin(t *testing.T) {
	e := newEnv(t)
	a := e.add(t, deviceModelRow{name: "A", memory: 100})
	b := e.add(t, deviceModelRow{name: "B", memory: 100})
	monitor, _ := userCtxWithID(rbac.Monitor)
	name := "x"

	for role, ctx := range map[string]context.Context{"user": e.user, "monitor": monitor} {
		for op, err := range map[string]error{
			"Update": second(e.store.Update(ctx, a, devicemodel.UpdateInput{DisplayName: &name})),
			"Purge":  second(e.store.Purge(ctx, a)),
			"Merge":  second(e.store.Merge(ctx, devicemodel.MergeInput{TargetID: a, SourceID: b})),
		} {
			if !errors.Is(err, errcode.Forbidden) {
				t.Errorf("%s by a %s = %v, want Forbidden", op, role, err)
			}
		}
		updated, err := e.store.PartialBulkUpdate(ctx, []devicemodel.UpdateItem{{ID: a, Input: devicemodel.UpdateInput{DisplayName: &name}}})
		if err != nil || len(updated.Failed) != 1 || !errors.Is(updated.Failed[0].Err, errcode.Forbidden) {
			t.Errorf("PartialBulkUpdate by a %s = %+v, %v", role, updated, err)
		}
		purged, err := e.store.PartialBulkPurge(ctx, []devicemodelentity.DeviceModelID{a})
		if err != nil || len(purged.Failed) != 1 || !errors.Is(purged.Failed[0].Err, errcode.Forbidden) {
			t.Errorf("PartialBulkPurge by a %s = %+v, %v", role, purged, err)
		}
	}
}

func second[T any](_ T, err error) error { return err }

// A replica without a session that has not ended and has no recorded device waits as a kernel
// does.
func TestMergeWaitsForAReplicaWithNoDevice(t *testing.T) {
	e := newEnv(t)
	r := newRefs(t, e)
	target := e.add(t, deviceModelRow{name: "target", memory: 100})
	source := e.add(t, deviceModelRow{name: "source", memory: 100})
	dep := r.deployment(t)
	revision, replica := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	r.exec(t, `INSERT INTO deployment_revisions (id, deployment_id, revision_number, termination_grace_period, device_model_id)
		VALUES ($1, $2, 1, 0, $3)`, revision, dep, source.UUID())
	// The replica group is not a row of the database.
	err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, runtime_id)
			VALUES ($1, $2, uuid_generate_v7(), $3, 'running', now(), 'active', 'pod')`, replica, dep, revision)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	in := devicemodel.MergeInput{TargetID: target, SourceID: source}
	if _, err := e.store.Merge(e.admin, in); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("Merge with a waiting replica = %v, want Conflict", err)
	}
	r.exec(t, `INSERT INTO kernel_devices (replica_id, agent_device_id, memory) SELECT $1, id, memory FROM agent_devices WHERE id = $2`,
		replica, r.device(t, source))
	if _, err := e.store.Merge(e.admin, in); err != nil {
		t.Fatalf("Merge with a recorded replica = %v", err)
	}
}
