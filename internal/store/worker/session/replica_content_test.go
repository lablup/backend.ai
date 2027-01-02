package workersession_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/sessionvalues"
)

// completeContent is the content of a revision with every value set.
func completeContent() *deployment.RevisionContent {
	uid, gid := int32(5000), int32(5001)
	return &deployment.RevisionContent{
		UID: &uid, MainGID: &gid, SupplementaryGIDs: []int32{5002}, UseSudo: true,
		Interpolation: &sessionvalues.Interpolation{Delimiters: []sessionvalues.Delimiter{{Start: "<<", End: ">>"}}},
		ImageCommand:  []string{"/stored", "run"},
		ServicePorts:  "stored:http:9000",
	}
}

// made is what the session of a replica took from the revision and the profiles.
type made struct {
	UID, MainGID  *int32
	GIDs          []int32
	Sudo          bool
	Interpolation string
	Command       []string
	Apps          []string
	Environ       int
	Mounts        int
}

func (w *replicaWorld) made(t *testing.T, res deployment.SessionResult) made {
	t.Helper()
	if res.Rejected != "" {
		t.Fatalf("the session was refused: %s", res.Rejected)
	}
	id := res.SessionID.UUID()
	var m made
	var raw []byte
	err := w.e.Pool.QueryRow(t.Context(), `SELECT k.uid, k.main_gid, k.supplementary_gids, s.use_sudo, s.interpolation, g.image_command,
			ARRAY(SELECT a.name || ':' || a.protocol || ':' || a.port FROM session_apps a WHERE a.session_id = s.id ORDER BY a.port),
			(SELECT count(*) FROM kernel_group_environ e WHERE e.kernel_group_id = g.id),
			(SELECT count(*) FROM kernel_group_vfolder_mounts v WHERE v.kernel_group_id = g.id)
		FROM sessions s JOIN kernel_groups g ON g.session_id = s.id JOIN kernels k ON k.kernel_group_id = g.id WHERE s.id = $1`, id).
		Scan(&m.UID, &m.MainGID, &m.GIDs, &m.Sudo, &raw, &m.Command, &m.Apps, &m.Environ, &m.Mounts)
	if err != nil {
		t.Fatal(err)
	}
	var in sessionvalues.Interpolation
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	for _, d := range in.Delimiters {
		m.Interpolation += d.Start + d.End
	}
	return m
}

// profileOfEverything links to the project a profile that sets every value a replica could take.
func (w *replicaWorld) profileOfEverything(t *testing.T) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := w.e.Pool.QueryRow(t.Context(), `INSERT INTO session_profiles (name, container_uid, container_main_gid, supplementary_gids, use_sudo,
			interpolation_delimiters, kernel_environ, kernel_shared_memory, kernel_bootstrap_script)
		VALUES ('sp-'||gen_random_uuid()::text, 3000, 3001, '{3002}', true, '[{"start":"[[","end":"]]"}]', '{"FROM":"profile"}', 1048576, 'profile')
		RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	w.exec(t, `INSERT INTO session_profile_mounts (session_profile_id, vfolder_id) VALUES ($1, $2)`, id, w.folder)
	w.exec(t, `UPDATE projects SET session_profile_id = $2 WHERE id = $1`, w.e.Project, id)
	return id
}

// The session of a complete revision takes the values of the revision and none of the profiles,
// also after a profile changes.
func TestReplicaSessionOfACompleteRevisionTakesNoProfileValue(t *testing.T) {
	w := newReplicaWorld(t)
	w.exec(t, `UPDATE images SET entrypoint = '{/image}', cmd = '{}', labels = '{"ai.backend.service-ports":"image:http:8000"}' WHERE id = $1`, w.image)
	profile := w.profileOfEverything(t)
	check := func(step string) {
		t.Helper()
		in := w.replica()
		in.Content = *completeContent()
		res := w.create(t, in)
		got := w.made(t, res)
		if got.UID == nil || *got.UID != 5000 || got.MainGID == nil || *got.MainGID != 5001 || !slices.Equal(got.GIDs, []int32{5002}) {
			t.Errorf("%s: account = %v %v %v, want that of the revision", step, got.UID, got.MainGID, got.GIDs)
		}
		if !got.Sudo || got.Interpolation != "<<>>" || !slices.Equal(got.Command, []string{"/stored", "run"}) {
			t.Errorf("%s: sudo %v, delimiters %q, command %v, want those of the revision", step, got.Sudo, got.Interpolation, got.Command)
		}
		if !slices.Equal(got.Apps, []string{"ttyd:http:7681", "stored:http:9000"}) {
			t.Errorf("%s: apps = %v, want those of the revision", step, got.Apps)
		}
		if got.Environ != 0 || got.Mounts != 0 {
			t.Errorf("%s: %d environment variables and %d mounts of the profile, want none", step, got.Environ, got.Mounts)
		}
		if n := w.count(t, `SELECT count(*) FROM kernel_groups WHERE session_id = $1 AND shmem IS NULL AND bootstrap_script IS NULL`, res.SessionID.UUID()); n != 1 {
			t.Errorf("%s: the kernel group took the shared memory or the bootstrap script of the profile", step)
		}
	}
	check("with a profile")
	w.exec(t, `UPDATE session_profiles SET container_uid = 4000, use_sudo = false, kernel_environ = '{"LATER":"1"}' WHERE id = $1`, profile)
	check("after the profile changed")
}

// A value a complete revision does not set takes the default, not that of a profile.
func TestReplicaSessionOfACompleteRevisionWithNothingSetTakesTheDefaults(t *testing.T) {
	w := newReplicaWorld(t)
	w.exec(t, `UPDATE images SET entrypoint = '{/image}', cmd = '{}', labels = '{"ai.backend.service-ports":"image:http:8000"}' WHERE id = $1`, w.image)
	w.profileOfEverything(t)
	in := w.replica()
	in.Content = deployment.RevisionContent{ImageCommand: []string{}}
	got := w.made(t, w.create(t, in))
	if got.UID != nil || got.MainGID != nil || len(got.GIDs) != 0 || got.Sudo || got.Interpolation != "${{}}" {
		t.Errorf("account %v %v %v, sudo %v, delimiters %q, want the defaults", got.UID, got.MainGID, got.GIDs, got.Sudo, got.Interpolation)
	}
	if got.Command == nil || len(got.Command) != 0 || !slices.Equal(got.Apps, []string{"ttyd:http:7681"}) {
		t.Errorf("command %#v, apps %v, want an empty command and the terminal", got.Command, got.Apps)
	}
}

// A complete revision that does not know the command of its image reads it at the creation.
func TestReplicaSessionOfACompleteRevisionWithNoImageCommandReadsTheImage(t *testing.T) {
	w := newReplicaWorld(t)
	w.exec(t, `UPDATE images SET entrypoint = '{/image}', cmd = '{serve}' WHERE id = $1`, w.image)
	in := w.replica()
	in.Content = *completeContent()
	in.Content.ImageCommand = nil
	if got := w.made(t, w.create(t, in)); !slices.Equal(got.Command, []string{"/image", "serve"}) {
		t.Errorf("command = %v, want that of the image", got.Command)
	}
}

// The resource policies of the owners, that of a resource group assignment included, apply to the
// session of a complete revision.
func TestReplicaSessionOfACompleteRevisionIsRefusedByAPolicy(t *testing.T) {
	w := newReplicaWorld(t)
	policy := func(set string) uuid.UUID {
		var id uuid.UUID
		if err := w.e.Pool.QueryRow(t.Context(), `INSERT INTO resource_policies (name, default_for_unspecified, `+set+`)
			VALUES ('rp-'||gen_random_uuid()::text, 'UNLIMITED', false) RETURNING id`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	w.exec(t, `INSERT INTO project_resource_group_assignments (project_id, resource_group_id, resource_policy_id) VALUES ($1, $2, $3)`,
		w.e.Project, entity.NewID[entity.ResourceGroupKind](w.group).UUID(), policy("allow_sudo"))
	in := w.replica()
	in.Content = *completeContent()
	if res := w.create(t, in); res.Rejected == "" {
		t.Fatal("a session with sudo was made over the policy of the assignment")
	}
	if n := w.count(t, `SELECT count(*) FROM sessions`); n != 0 {
		t.Errorf("%d sessions after the refusal, want none", n)
	}
}
