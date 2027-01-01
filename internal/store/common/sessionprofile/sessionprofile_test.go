package sessionprofile_test

import (
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/sessionvalues"
	"github.com/lablup/backend.ai/internal/store/common/sessionprofile"
)

// The uid of each profile, which names it in the expected lists.
const (
	projectUID   = 1000
	personalUID  = 1500
	userUID      = 2000
	domainUID    = 3000
	groupUID     = 4000
	projectAsUID = 1100
	userAsUID    = 2100
	domainAsUID  = 3100
)

type world struct {
	pool    *pgxpool.Pool
	targets sessionprofile.Targets
}

func newWorld(t *testing.T) *world {
	t.Helper()
	pool := dbtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{})
	w := &world{pool: pool, targets: sessionprofile.Targets{
		Domain:  domain,
		Project: seed.NewProject(t, pool, seed.Project{Domain: domain}),
		User:    seed.NewUser(t, pool, seed.User{Domain: domain}),
	}}
	scheduling := w.insert(t, `INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ('sp', 'fifo', '{}') RETURNING id`)
	w.targets.ResourceGroup = entity.NewID[entity.ResourceGroupKind](
		w.insert(t, `INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ('rg', $1) RETURNING id`, scheduling))
	return w
}

func (w *world) insert(t *testing.T, sql string, args ...any) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := w.pool.QueryRow(t.Context(), sql, args...).Scan(&id); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (w *world) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := w.pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (w *world) profile(t *testing.T, uid int) uuid.UUID {
	t.Helper()
	return w.insert(t, `INSERT INTO session_profiles (name, container_uid) VALUES ('sp-'||gen_random_uuid()::text, $1) RETURNING id`, uid)
}

// ownProfiles links a profile of its own to each target.
func (w *world) ownProfiles(t *testing.T) {
	t.Helper()
	w.exec(t, `UPDATE projects SET session_profile_id = $2 WHERE id = $1`, w.targets.Project.UUID(), w.profile(t, projectUID))
	w.exec(t, `UPDATE users SET session_profile_id = $2 WHERE id = $1`, w.targets.User.UUID(), w.profile(t, userUID))
	w.exec(t, `UPDATE domains SET session_profile_id = $2 WHERE id = $1`, w.targets.Domain.UUID(), w.profile(t, domainUID))
	w.exec(t, `UPDATE resource_groups SET session_profile_id = $2 WHERE id = $1`, w.targets.ResourceGroup.UUID(), w.profile(t, groupUID))
}

func (w *world) read(t *testing.T) sessionprofile.Result {
	t.Helper()
	var out sessionprofile.Result
	err := pgx.BeginFunc(t.Context(), w.pool, func(tx pgx.Tx) error {
		var err error
		out, err = sessionprofile.New().Read(t.Context(), tx, w.targets)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func uids(profiles []sessionvalues.Profile) []int32 {
	var out []int32
	for _, p := range profiles {
		if p.UID == nil {
			out = append(out, 0)
			continue
		}
		out = append(out, *p.UID)
	}
	return out
}

func TestReadListsTheProfilesInOrder(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.ownProfiles(t)
	w.exec(t, `UPDATE users SET container_uid = $2, container_main_gid = 7, container_gids = '{8,9}' WHERE id = $1`, w.targets.User.UUID(), personalUID)

	got := w.read(t)
	if want := []int32{projectUID, personalUID, userUID, domainUID, groupUID}; !reflect.DeepEqual(uids(got.Profiles), want) {
		t.Fatalf("profiles %v, want %v", uids(got.Profiles), want)
	}
	personal := got.Profiles[1]
	if personal.MainGID == nil || *personal.MainGID != 7 || !reflect.DeepEqual(personal.SupplementaryGIDs, []int32{8, 9}) {
		t.Errorf("personal values %+v", personal)
	}
	if got.AssignedPolicies != (sessionprofile.Policies{}) {
		t.Errorf("policies %+v, want none", got.AssignedPolicies)
	}
}

func TestReadTakesTheProfileOfTheAssignmentInPlaceOfTheOwn(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.ownProfiles(t)
	group := w.targets.ResourceGroup.UUID()
	projectPolicy := seed.NewResourcePolicy(t, w.pool, seed.ResourcePolicy{})
	userPolicy := seed.NewResourcePolicy(t, w.pool, seed.ResourcePolicy{})
	domainPolicy := seed.NewResourcePolicy(t, w.pool, seed.ResourcePolicy{})
	w.exec(t, `INSERT INTO project_resource_group_assignments (project_id, resource_group_id, resource_policy_id, session_profile_id) VALUES ($1, $2, $3, $4)`,
		w.targets.Project.UUID(), group, projectPolicy.UUID(), w.profile(t, projectAsUID))
	w.exec(t, `INSERT INTO user_resource_group_assignments (user_id, resource_group_id, resource_policy_id, session_profile_id) VALUES ($1, $2, $3, $4)`,
		w.targets.User.UUID(), group, userPolicy.UUID(), w.profile(t, userAsUID))
	w.exec(t, `INSERT INTO domain_resource_group_assignments (domain_id, resource_group_id, resource_policy_id, session_profile_id) VALUES ($1, $2, $3, $4)`,
		w.targets.Domain.UUID(), group, domainPolicy.UUID(), w.profile(t, domainAsUID))

	got := w.read(t)
	// The user has no uid of its own, so the personal values have none.
	if want := []int32{projectAsUID, 0, userAsUID, domainAsUID, groupUID}; !reflect.DeepEqual(uids(got.Profiles), want) {
		t.Fatalf("profiles %v, want %v", uids(got.Profiles), want)
	}
	p := got.AssignedPolicies
	if p.Project == nil || *p.Project != projectPolicy || p.User == nil || *p.User != userPolicy || p.Domain == nil || *p.Domain != domainPolicy {
		t.Errorf("policies %+v", p)
	}
}

func TestReadSkipsATargetWithNoProfile(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.exec(t, `UPDATE domains SET session_profile_id = $2 WHERE id = $1`, w.targets.Domain.UUID(), w.profile(t, domainUID))
	policy := seed.NewResourcePolicy(t, w.pool, seed.ResourcePolicy{})
	w.exec(t, `INSERT INTO user_resource_group_assignments (user_id, resource_group_id, resource_policy_id) VALUES ($1, $2, $3)`,
		w.targets.User.UUID(), w.targets.ResourceGroup.UUID(), policy.UUID())

	got := w.read(t)
	if want := []int32{0, domainUID}; !reflect.DeepEqual(uids(got.Profiles), want) {
		t.Fatalf("profiles %v, want %v", uids(got.Profiles), want)
	}
	if got.AssignedPolicies.User == nil || *got.AssignedPolicies.User != policy || got.AssignedPolicies.Project != nil {
		t.Errorf("policies %+v", got.AssignedPolicies)
	}
}

func TestReadReadsTheValuesOfAProfile(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	profile := w.profile(t, groupUID)
	w.exec(t, `UPDATE resource_groups SET session_profile_id = $2 WHERE id = $1`, w.targets.ResourceGroup.UUID(), profile)
	w.exec(t, `UPDATE session_profiles SET kernel_environ = '{"B":"2","A":"1"}',
		interpolation_delimiters = '[{"start":"<<","end":">>"}]', kernel_batch_timeout_seconds = 90 WHERE id = $1`, profile)
	w.exec(t, `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ('cpu', 'count'), ('mem', 'bytes') ON CONFLICT (slot_name) DO NOTHING`)
	w.exec(t, `INSERT INTO session_profile_kernel_slots (session_profile_id, resource_slot_type_id, quantity)
		SELECT $1, id, CASE slot_name WHEN 'cpu' THEN 2 ELSE 1024 END FROM resource_slot_types WHERE slot_name IN ('cpu', 'mem')`, profile)
	var folders []entity.VFolderID
	for _, name := range []string{"first", "second"} {
		id := w.insert(t, `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
			VALUES ($1, $2, '/mnt/x', 'user:x', 'general', false, 'rw', 'ready') RETURNING id`, name, w.targets.Project.UUID())
		folders = append(folders, entity.NewID[entity.VFolderKind](id))
	}
	w.exec(t, `INSERT INTO session_profile_mounts (session_profile_id, vfolder_id, mount_destination, subpath, mount_permission) VALUES ($1, $2, '/data', 'sub', 'ro')`,
		profile, folders[0].UUID())
	w.exec(t, `INSERT INTO session_profile_mounts (session_profile_id, vfolder_id) VALUES ($1, $2)`, profile, folders[1].UUID())

	got := w.read(t).Profiles
	if len(got) != 2 {
		t.Fatalf("%d profiles, want the personal values and the resource group", len(got))
	}
	p := got[1]
	interpolation := &sessionvalues.Interpolation{Delimiters: []sessionvalues.Delimiter{{Start: "<<", End: ">>"}}}
	if !reflect.DeepEqual(p.Interpolation, interpolation) {
		t.Errorf("interpolation %+v, want %+v", p.Interpolation, interpolation)
	}
	if p.BatchTimeoutSec == nil || *p.BatchTimeoutSec != 90 {
		t.Errorf("batch timeout %v, want 90", p.BatchTimeoutSec)
	}
	slots := []sessionvalues.SlotInput{{SlotName: "cpu", Quantity: "2.000000"}, {SlotName: "mem", Quantity: "1024.000000"}}
	if !reflect.DeepEqual(p.Slots, slots) {
		t.Errorf("slots %+v, want %+v", p.Slots, slots)
	}
	environ := []sessionvalues.EnvironInput{{Key: "A", Value: "1"}, {Key: "B", Value: "2"}}
	if !reflect.DeepEqual(p.Environ, environ) {
		t.Errorf("environment %+v, want %+v", p.Environ, environ)
	}
	dest, subpath, permission := "/data", "sub", "ro"
	mounts := []sessionvalues.MountInput{
		{VFolderID: folders[0], MountDestination: &dest, Subpath: &subpath, Permission: &permission},
		{VFolderID: folders[1]},
	}
	if !reflect.DeepEqual(p.Mounts, mounts) {
		t.Errorf("mounts %+v, want %+v", p.Mounts, mounts)
	}
}
