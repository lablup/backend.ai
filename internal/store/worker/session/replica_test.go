package workersession_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

const gib = 1 << 30

// replicaWorld is a database with what the session of a replica refers to: a resource group
// whose scheduling profile gives one cuda.shares 1 GiB, the slot types, a ready image, a folder
// and a session group.
type replicaWorld struct {
	e                        *sessiontest.Env
	ctx                      context.Context
	group, image, folder, sg uuid.UUID
	mem, cudaMem, cudaShares uuid.UUID
	cudaDevice               uuid.UUID
}

func newReplicaWorld(t *testing.T) *replicaWorld {
	t.Helper()
	pool := dbtest.New(t)
	e := sessiontest.New(t, pool)
	w := &replicaWorld{e: e, ctx: requestctx.WithActor(t.Context(), requestctx.WorkerActor())}
	scan := func(sql string, args ...any) uuid.UUID {
		var id uuid.UUID
		if err := pool.QueryRow(t.Context(), sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	slot := func(name string) uuid.UUID {
		return scan(`INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ($1, 'count') ON CONFLICT (slot_name) DO UPDATE SET slot_name = excluded.slot_name RETURNING id`, name)
	}
	seed.NewCudaMemSlot(t, pool)
	w.mem, w.cudaMem, w.cudaShares, w.cudaDevice = slot("mem"), slot("cuda.mem"), slot("cuda.shares"), slot("cuda.device")
	profile := scan(`INSERT INTO scheduling_profiles (name, scheduler, handler_options, cuda_share_unit_memory) VALUES ('sp-'||gen_random_uuid()::text, 'fifo', '{}', $1) RETURNING id`, int64(gib))
	w.group = scan(`INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ('rg-'||gen_random_uuid()::text, $1) RETURNING id`, profile)
	w.image = scan(`WITH r AS (INSERT INTO container_registries (registry_name, url, type) VALUES ('r'||gen_random_uuid()::text, 'https://r.example.com', 'docker') RETURNING id),
		n AS (INSERT INTO container_registry_namespaces (registry_id, namespace) SELECT id, 'lib' FROM r RETURNING id)
		INSERT INTO images (name, registry, project, image, tag, namespace_id, architecture, config_digest, size_bytes, type, labels)
		SELECT 'img-'||gen_random_uuid()::text, 'registry.example.com', 'lib', 'img', 'latest', n.id, 'x86_64', repeat('a', 72), 1, 'COMPUTE', '{}'::json FROM n
		RETURNING id`)
	w.folder = scan(`INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('model', $1, '/mnt/model', 'user:x', 'model', false, 'rw', 'ready') RETURNING id`, e.Project)
	for _, rel := range []struct {
		table, column string
		id            uuid.UUID
	}{{"project_resource_group_relations", "project_id", e.Project}, {"domain_resource_group_relations", "domain_id", e.Domain}} {
		scan(`INSERT INTO `+rel.table+` (`+rel.column+`, resource_group_id) VALUES ($1, $2) RETURNING `+rel.column, rel.id, w.group)
	}
	w.sg = scan(`INSERT INTO session_groups (project_id, owner_user_id, placement_direction, placement_enforcement) VALUES ($1, $2, 'spread', 'preferred') RETURNING id`, e.Project, e.User)
	domain := entity.RuntimeID{Type: entity.DomainKind{}.Type(), UUID: e.Domain}
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		if err := graph.New().ProvisionGlobal(t.Context(), tx, domain); err != nil {
			return err
		}
		for _, id := range []entity.RuntimeID{{Type: entity.UserKind{}.Type(), UUID: e.User}, {Type: entity.ProjectKind{}.Type(), UUID: e.Project}} {
			if err := graph.New().ProvisionIn(t.Context(), tx, id, []entity.RuntimeID{domain}); err != nil {
				return err
			}
		}
		return graph.New().ResetShare(t.Context(), tx, graph.Link{Scope: entity.RuntimeID{Type: entity.ProjectKind{}.Type(), UUID: e.Project}, Entity: entity.RuntimeID{Type: entity.UserKind{}.Type(), UUID: e.User}}, rbac.PermissionRead)
	})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func slotOf(id uuid.UUID, quantity string) deployment.Slot {
	return deployment.Slot{TypeID: entity.NewID[entity.ResourceSlotTypeKind](id), Quantity: quantity}
}

// replica is the request of the session of a new replica of one kernel with cpu 1 and mem 1 GiB.
func (w *replicaWorld) replica() deployment.ReplicaSession {
	image := entity.NewID[entity.ImageKind](w.image)
	return deployment.ReplicaSession{
		ReplicaID:      deployment.ReplicaID(entity.NewID[deployment.ReplicaKind](uuid.Must(uuid.NewV7()))),
		SessionGroupID: entity.NewID[entity.SessionGroupKind](w.sg),
		DomainID:       entity.NewID[entity.DomainKind](w.e.Domain), ProjectID: entity.NewID[entity.ProjectKind](w.e.Project),
		OwnerID: entity.NewID[entity.UserKind](w.e.User), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](w.group),
		ImageID: &image, ClusterMode: "single-node", ClusterSize: 1,
		Resources:            []deployment.Slot{slotOf(w.e.Slot, "1"), slotOf(w.mem, "1073741824")},
		AgentSelectionPolicy: deployment.AgentSelectionPreferred,
	}
}

// create runs the creation in a transaction without the foreign keys, so the test needs no row
// of a replica.
func (w *replicaWorld) create(t *testing.T, in deployment.ReplicaSession) deployment.SessionResult {
	t.Helper()
	var out deployment.SessionResult
	err := pgx.BeginFunc(w.ctx, w.e.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(w.ctx, `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		var err error
		out, err = workersession.NewReplicaSessions().Create(w.ctx, tx, in)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (w *replicaWorld) terminate(t *testing.T, force bool, ids ...entity.SessionID) {
	t.Helper()
	err := pgx.BeginFunc(w.ctx, w.e.Pool, func(tx pgx.Tx) error {
		return workersession.NewReplicaSessions().Terminate(w.ctx, tx, ids, force)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// slotsOf returns the requested quantity of each slot name of the kernel group of the session.
func (w *replicaWorld) slotsOf(t *testing.T, id entity.SessionID) map[string]string {
	t.Helper()
	rows, err := w.e.Pool.Query(t.Context(), `SELECT t.slot_name, s.quantity::text FROM kernel_group_resource_slots s
		JOIN kernel_groups g ON g.id = s.kernel_group_id JOIN resource_slot_types t ON t.id = s.resource_slot_type_id
		WHERE g.session_id = $1 AND g.role = 'main'`, id.UUID())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var name, q string
		if err := rows.Scan(&name, &q); err != nil {
			t.Fatal(err)
		}
		out[name] = q
	}
	return out
}

func (w *replicaWorld) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := w.e.Pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The session of a replica is a pending inference session of the replica with its kernel group,
// kernel and allocations, the node of the permission graph and the first history rows.
func TestReplicaSessionIsMade(t *testing.T) {
	w := newReplicaWorld(t)
	in := w.replica()
	in.Environ = []byte(`{"B":"2","A":"1"}`)
	startup := "serve"
	in.StartupCommand = &startup
	dest := "/models"
	folder := entity.NewID[entity.VFolderKind](w.folder)
	in.Mounts = []deployment.Mount{{VFolderID: &folder, Destination: &dest, Permission: "ro"}}
	res := w.create(t, in)
	if res.Rejected != "" {
		t.Fatalf("the session was refused: %s", res.Rejected)
	}
	id := res.SessionID.UUID()
	var kind, state, desired string
	var replica uuid.UUID
	if err := w.e.Pool.QueryRow(t.Context(), `SELECT session_type, state, desired_state, replica_id FROM sessions WHERE id = $1`, id).Scan(&kind, &state, &desired, &replica); err != nil {
		t.Fatal(err)
	}
	if kind != "inference" || state != "pending" || desired != "running" || replica != in.ReplicaID.UUID() {
		t.Errorf("session = %s %s %s %s, want a pending inference session that runs, of the replica", kind, state, desired, replica)
	}
	if n := w.count(t, `SELECT count(*) FROM kernels k JOIN resource_allocations a ON a.kernel_id = k.id WHERE k.session_id = $1`, id); n != 2 {
		t.Errorf("%d allocations, want 2: cpu and mem of the kernel", n)
	}
	var command, role string
	if err := w.e.Pool.QueryRow(t.Context(), `SELECT role, startup_command FROM kernel_groups WHERE session_id = $1`, id).Scan(&role, &command); err != nil || role != "main" || command != "serve" {
		t.Errorf("kernel group = %s %q, %v", role, command, err)
	}
	if n := w.count(t, `SELECT count(*) FROM kernel_group_environ e JOIN kernel_groups g ON g.id = e.kernel_group_id WHERE g.session_id = $1`, id); n != 2 {
		t.Errorf("%d environment variables, want 2", n)
	}
	var mountDest, perm string
	if err := w.e.Pool.QueryRow(t.Context(), `SELECT m.mount_destination, m.mount_perm FROM kernel_group_vfolder_mounts m JOIN kernel_groups g ON g.id = m.kernel_group_id WHERE g.session_id = $1`, id).Scan(&mountDest, &perm); err != nil || mountDest != dest || perm != "ro" {
		t.Errorf("mount = %q %q, %v", mountDest, perm, err)
	}
	if n := w.count(t, `SELECT count(*) FROM virtual_entities WHERE entity_id = $1`, id); n == 0 {
		t.Errorf("the session has no node in the permission graph")
	}
	if n := w.count(t, `SELECT count(*) FROM transition_history WHERE target_id = $1`, id); n < 2 {
		t.Errorf("%d history rows of the session, want its desired state and its state", n)
	}
	if n := w.count(t, `SELECT count(*) FROM session_apps WHERE session_id = $1 AND name = 'ttyd' AND protocol = 'http' AND port = 7681`, id); n != 1 {
		t.Errorf("%d terminal apps of the session, want 1", n)
	}
	// A replica takes no list of ingress frontends: the column default stays.
	if n := w.count(t, `SELECT count(*) FROM sessions WHERE id = $1 AND ingress_on_app_start`, id); n != 1 {
		t.Errorf("%d sessions with ingress_on_app_start, want 1", n)
	}
}

// A replica of an owner who is a member of the project and has no link to the resource group is
// made.
func TestReplicaSessionOfAMemberWithNoUserResourceGroupLinkIsMade(t *testing.T) {
	w := newReplicaWorld(t)
	if n := w.count(t, `SELECT count(*) FROM user_resource_group_relations WHERE user_id = $1`, w.e.User); n != 0 {
		t.Fatalf("%d user links, want none", n)
	}
	if res := w.create(t, w.replica()); res.Rejected != "" {
		t.Fatalf("the session was refused: %s", res.Rejected)
	}
}

// A revision that asks cuda.shares makes a session of cuda.mem: the shares times the memory of
// one share of the scheduling profile.
func TestReplicaSessionConvertsCudaShares(t *testing.T) {
	w := newReplicaWorld(t)
	in := w.replica()
	in.Resources = append(in.Resources, slotOf(w.cudaShares, "2"))
	res := w.create(t, in)
	if res.Rejected != "" {
		t.Fatalf("the session was refused: %s", res.Rejected)
	}
	slots := w.slotsOf(t, res.SessionID)
	if _, ok := slots["cuda.shares"]; ok {
		t.Errorf("slots = %v, want no cuda.shares", slots)
	}
	if got := strings.TrimSuffix(slots["cuda.mem"], ".000000"); got != "2147483648" {
		t.Errorf("cuda.mem = %q, want 2 shares of 1 GiB", slots["cuda.mem"])
	}
	if n := w.count(t, `SELECT count(*) FROM resource_allocations a JOIN kernels k ON k.id = a.kernel_id JOIN resource_slot_types t ON t.id = a.resource_slot_type_id
		WHERE k.session_id = $1 AND t.slot_name = 'cuda.mem' AND a.requested = 2147483648`, res.SessionID.UUID()); n != 1 {
		t.Errorf("%d allocations of 2 GiB of cuda.mem, want 1", n)
	}
}

// cuda.device asks whole devices: the group holds the number and cuda.mem 0.
func TestReplicaSessionConvertsCudaDevices(t *testing.T) {
	w := newReplicaWorld(t)
	in := w.replica()
	in.Resources = append(in.Resources, slotOf(w.cudaDevice, "1"))
	res := w.create(t, in)
	if res.Rejected != "" {
		t.Fatalf("the session was refused: %s", res.Rejected)
	}
	if n := w.count(t, `SELECT cuda_devices FROM kernel_groups WHERE session_id = $1`, res.SessionID.UUID()); n != 1 {
		t.Errorf("cuda_devices = %d, want 1", n)
	}
	if slots := w.slotsOf(t, res.SessionID); strings.TrimSuffix(slots["cuda.mem"], ".000000") != "0" {
		t.Errorf("slots = %v, want cuda.mem 0", slots)
	}
}

// A replica of more than one kernel is a main kernel and the sub kernels, and owns a network of the
// driver of its resource group when the group has one.
func TestReplicaSessionOfManyKernelsOwnsANetwork(t *testing.T) {
	w := newReplicaWorld(t)
	in := w.replica()
	in.ClusterSize = 3
	w.exec(t, `UPDATE resource_groups SET network_driver = 'kubernetes' WHERE id = $1`, w.group)
	res := w.create(t, in)
	if res.Rejected != "" {
		t.Fatalf("the session was refused: %s", res.Rejected)
	}
	id := res.SessionID.UUID()
	if n := w.count(t, `SELECT count(*) FROM kernels WHERE session_id = $1`, id); n != 3 {
		t.Errorf("%d kernels, want 3", n)
	}
	if n := w.count(t, `SELECT count(*) FROM kernels WHERE session_id = $1 AND cluster_hostname IN ('main1', 'sub1', 'sub2')`, id); n != 3 {
		t.Errorf("%d kernels of main1, sub1 and sub2, want 3", n)
	}
	if n := w.count(t, `SELECT count(*) FROM sessions s JOIN networks n ON n.id = s.network_id
		WHERE s.id = $1 AND s.network_type = 'volatile' AND n.owner_session_id = s.id AND n.state = 'creating' AND n.driver = 'kubernetes'`, id); n != 1 {
		t.Errorf("the session owns %d networks of the driver, want 1", n)
	}
	if n := w.count(t, `SELECT count(*) FROM runtime_objects o JOIN sessions s ON s.network_id::text = o.external_id WHERE o.external_kind = 'network' AND s.id = $1`, id); n != 1 {
		t.Errorf("%d runtime objects of the network, want 1", n)
	}
	single := w.create(t, w.replica())
	if n := w.count(t, `SELECT count(*) FROM sessions WHERE id = $1 AND network_id IS NOT NULL`, single.SessionID.UUID()); n != 0 {
		t.Errorf("a session of one kernel owns a network")
	}
	w.exec(t, `UPDATE resource_groups SET network_driver = NULL WHERE id = $1`, w.group)
	noDriver := in
	noDriver.ReplicaID = deployment.ReplicaID(entity.NewID[deployment.ReplicaKind](uuid.Must(uuid.NewV7())))
	bare := w.create(t, noDriver)
	if n := w.count(t, `SELECT count(*) FROM sessions WHERE id = $1 AND network_id IS NOT NULL`, bare.SessionID.UUID()); n != 0 {
		t.Errorf("a session of a resource group with no driver owns a network")
	}
}

// A revision of devices holds cuda.mem 0 and the device count, and the kernel group of the
// replica session asks for the devices. A revision stored before holds cuda.shares and no count.
func TestReplicaSessionAsksForTheDevicesOfTheRevision(t *testing.T) {
	w := newReplicaWorld(t)
	in := w.replica()
	in.Resources = append(in.Resources, slotOf(w.cudaMem, "0"))
	in.CudaDevices = 2
	res := w.create(t, in)
	if res.Rejected != "" {
		t.Fatalf("the session was refused: %s", res.Rejected)
	}
	if n := w.count(t, `SELECT cuda_devices FROM kernel_groups WHERE session_id = $1`, res.SessionID.UUID()); n != 2 {
		t.Errorf("cuda_devices = %d, want 2", n)
	}
	if got := w.slotsOf(t, res.SessionID)["cuda.mem"]; got != "0" && got != "0.000000" {
		t.Errorf("cuda.mem = %q, want 0", got)
	}
}

// A revision whose request is GPU 0 alone takes no slot of a session profile.
func TestReplicaSessionOfARevisionOfNoGPUTakesNoProfileSlot(t *testing.T) {
	w := newReplicaWorld(t)
	profile := w.e.GroupA
	w.exec(t, `INSERT INTO session_profiles (id, name) VALUES ($1, 'gpu-'||gen_random_uuid()::text)`, profile)
	w.exec(t, `INSERT INTO session_profile_kernel_slots (session_profile_id, resource_slot_type_id, quantity) VALUES ($1, $2, 5)`, profile, w.cudaMem)
	w.exec(t, `UPDATE resource_groups SET session_profile_id = $2 WHERE id = $1`, w.group, profile)
	stored, err := deployment.ConvertRevisionSlots(errcode.Create, deployment.SlotLayers{Request: []deployment.SlotInput{{SlotName: "cuda.device", Quantity: "0"}}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	in := w.replica()
	in.Resources = nil
	for _, s := range stored.Slots {
		in.Resources = append(in.Resources, slotOf(w.cudaMem, s.Quantity))
	}
	res := w.create(t, in)
	if res.Rejected != "" {
		t.Fatalf("the session was refused: %s", res.Rejected)
	}
	if got := w.slotsOf(t, res.SessionID); len(got) != 0 {
		t.Errorf("slots = %v, want none of the profile", got)
	}
}

// A request a rule refuses is answered as a refusal and writes no row.
func TestReplicaSessionRefusals(t *testing.T) {
	w := newReplicaWorld(t)
	unknown := w.replica()
	unknown.Resources = append(unknown.Resources, slotOf(uuid.Must(uuid.NewV7()), "1"))
	noImage := w.replica()
	noImage.ImageID = nil
	for name, in := range map[string]deployment.ReplicaSession{"an unknown slot type": unknown, "no image": noImage} {
		if res := w.create(t, in); res.Rejected == "" {
			t.Errorf("%s: the session was made", name)
		}
	}
	w.e.Tx(func(tx pgx.Tx) {
		w.e.Exec(tx, `UPDATE images SET state = 'deleted', deleted_at = now() WHERE id = @id`, pgx.NamedArgs{"id": w.image})
	})
	if res := w.create(t, w.replica()); res.Rejected == "" {
		t.Errorf("an image that is not ready: the session was made")
	}
	if n := w.count(t, `SELECT count(*) FROM sessions`); n != 0 {
		t.Errorf("%d sessions after the refusals, want none", n)
	}
}

// A new install has cpu and mem as required slots (migration 0073): a request that leaves one out
// is refused, and one that asks both is made.
func TestReplicaSessionRequiresCPUAndMemoryAsOnAnInstall(t *testing.T) {
	w := newReplicaWorld(t)
	if _, err := w.e.Pool.Exec(t.Context(), `UPDATE resource_slot_types SET required = true WHERE slot_name IN ('cpu', 'mem')`); err != nil {
		t.Fatal(err)
	}
	noMem := w.replica()
	noMem.Resources = []deployment.Slot{slotOf(w.e.Slot, "1")}
	if res := w.create(t, noMem); !strings.Contains(res.Rejected, "does not request the required slot mem") {
		t.Fatalf("a request without mem: rejected = %q, want the required slot mem named", res.Rejected)
	}
	if res := w.create(t, w.replica()); res.Rejected != "" {
		t.Fatalf("a request of cpu and mem: rejected = %q, want it made", res.Rejected)
	}
}

// The termination of a session writes desired_state terminated and the history row once; a force
// sets force_requested_at; a session that ended is left as it is.
func TestReplicaSessionTerminate(t *testing.T) {
	w := newReplicaWorld(t)
	first, second, ended := w.create(t, w.replica()).SessionID, w.create(t, w.replica()).SessionID, w.create(t, w.replica()).SessionID
	w.e.Tx(func(tx pgx.Tx) {
		w.e.Exec(tx, `UPDATE sessions SET state = 'terminated', desired_state = 'terminated', terminated_at = now() WHERE id = @id`, pgx.NamedArgs{"id": ended.UUID()})
	})
	w.terminate(t, false, first, ended)
	rows := func(id entity.SessionID) (string, bool) {
		var desired string
		var forced bool
		if err := w.e.Pool.QueryRow(t.Context(), `SELECT desired_state, force_requested_at IS NOT NULL FROM sessions WHERE id = $1`, id.UUID()).Scan(&desired, &forced); err != nil {
			t.Fatal(err)
		}
		return desired, forced
	}
	if d, f := rows(first); d != "terminated" || f {
		t.Errorf("first = %s forced %v, want terminated, not forced", d, f)
	}
	if d, f := rows(second); d != "running" || f {
		t.Errorf("second = %s forced %v, want it left as it is", d, f)
	}
	w.terminate(t, false, first)
	if n := w.count(t, `SELECT count(*) FROM transition_history WHERE target_id = $1 AND category = 'desired_state' AND to_state = 'terminated'`, first.UUID()); n != 1 {
		t.Errorf("%d history rows of the request, want 1: a repeat writes none", n)
	}
	w.terminate(t, true, first, second)
	if d, f := rows(first); d != "terminated" || !f {
		t.Errorf("first after a force = %s forced %v, want forced", d, f)
	}
	if d, f := rows(second); d != "terminated" || !f {
		t.Errorf("second after a force = %s forced %v, want forced", d, f)
	}
	if d, _ := rows(ended); d != "terminated" {
		t.Errorf("ended = %s", d)
	}
	if n := w.count(t, `SELECT count(*) FROM transition_history WHERE target_id = $1 AND category = 'desired_state'`, ended.UUID()); n != 1 {
		t.Errorf("%d desired state rows of the ended session, want only its first", n)
	}
}

func TestReplicaSessionAsksForTheDeviceModelOfTheRevision(t *testing.T) {
	w := newReplicaWorld(t)
	var id uuid.UUID
	if err := w.e.Pool.QueryRow(t.Context(), `INSERT INTO device_models (display_name, memory) VALUES ('H100', 80) RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	model := entity.NewID[devicemodelentity.Kind](id)
	in := w.replica()
	in.Resources = append(in.Resources, slotOf(w.cudaDevice, "1"))
	in.DeviceModelID = &model
	res := w.create(t, in)
	if res.Rejected != "" {
		t.Fatalf("the session was refused: %s", res.Rejected)
	}
	if n := w.count(t, `SELECT count(*) FROM kernel_groups WHERE session_id = $1 AND device_model_id = $2`, res.SessionID.UUID(), id); n != 1 {
		t.Errorf("kernel groups of the device model = %d, want 1", n)
	}
}

// A replica with no startup command keeps the command of its image: NULL while a scan has not
// saved it, and empty for an image that has none.
func TestReplicaSessionKeepsTheCommandOfItsImage(t *testing.T) {
	w := newReplicaWorld(t)
	for name, tc := range map[string]struct {
		set, startup string
		runs         bool
		want         []string
	}{
		"saved":              {set: `entrypoint = '{/entry}', cmd = '{serve,--port}'`, runs: true, want: []string{"/entry", "serve", "--port"}},
		"an image with none": {set: `entrypoint = '{}', cmd = '{}'`, runs: true, want: []string{}},
		"not saved":          {set: `entrypoint = NULL, cmd = NULL`, runs: true},
		"a startup command":  {set: `entrypoint = '{/entry}', cmd = '{}'`, startup: "serve"},
	} {
		if _, err := w.e.Pool.Exec(t.Context(), `UPDATE images SET `+tc.set+` WHERE id = $1`, w.image); err != nil {
			t.Fatal(err)
		}
		in := w.replica()
		if tc.startup != "" {
			in.StartupCommand = &tc.startup
		}
		res := w.create(t, in)
		var runs bool
		var command []string
		if err := w.e.Pool.QueryRow(t.Context(), `SELECT runs_image_command, image_command FROM kernel_groups WHERE session_id = $1`,
			res.SessionID.UUID()).Scan(&runs, &command); err != nil {
			t.Fatal(err)
		}
		if runs != tc.runs || !slices.Equal(command, tc.want) || (command == nil) != (tc.want == nil) {
			t.Errorf("%s: runs %v with %#v, want %v with %#v", name, runs, command, tc.runs, tc.want)
		}
	}
}
