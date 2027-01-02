package workersession_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/metricsendpoint"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

// KernelRequests fills the registry of the image and the volume and the relative path of a mount.
func TestKernelRequestsFillTheRegistryAndTheVolumeOfAMount(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	id, kernel := e.AddSession(e.GroupA, "spec")
	waiting(t, e, stay{session: id, kernel: kernel, state: "creating", age: time.Second})
	var registry, volume, vfolder uuid.UUID
	volume = uuid.Must(uuid.NewV7())
	ctx := t.Context()
	err := e.Pool.QueryRow(ctx, `WITH r AS (INSERT INTO container_registries (registry_name, url, type) VALUES ('spec', 'https://spec.example.com', 'docker') RETURNING id),
		n AS (INSERT INTO container_registry_namespaces (registry_id, namespace) SELECT id, 'lib' FROM r RETURNING id),
		i AS (INSERT INTO images (name, registry, project, image, tag, namespace_id, architecture, config_digest, size_bytes, type, labels)
			SELECT 'spec', 'registry.example.com', 'lib', 'spec', 'latest', n.id, 'x86_64', repeat('a', 72), 1, 'COMPUTE', '{}'::json FROM n RETURNING id)
		UPDATE kernel_groups SET image_id = (SELECT id FROM i) WHERE session_id = $1
		RETURNING (SELECT id FROM r)`, id).Scan(&registry)
	if err != nil {
		t.Fatal(err)
	}
	vfolder = uuid.Must(uuid.NewV7())
	unrecorded := uuid.Must(uuid.NewV7())
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO vfolders (id, name, project_id, storage_volume_id, quota_scope_id, default_mount_permission, state, relative_path)
			VALUES (@vfolder, 'v', @project, @volume, 'project:' || @project::uuid::text, 'rw', 'ready', 'ab/cd/data')`,
			pgx.NamedArgs{"vfolder": vfolder, "project": e.Project, "volume": volume})
		e.Exec(tx, `INSERT INTO vfolders (id, name, project_id, storage_volume_id, quota_scope_id, default_mount_permission, state)
			VALUES (@vfolder, 'w', @project, @volume, 'project:' || @project::uuid::text, 'rw', 'ready')`,
			pgx.NamedArgs{"vfolder": unrecorded, "project": e.Project, "volume": volume})
		e.Exec(tx, `INSERT INTO kernel_group_vfolder_mounts (kernel_group_id, vfolder_id, subpath, mount_destination, mount_perm)
			SELECT id, @vfolder, '.', '/home/work/data', 'rw' FROM kernel_groups WHERE session_id = @session`,
			pgx.NamedArgs{"vfolder": vfolder, "session": id})
		e.Exec(tx, `INSERT INTO kernel_group_vfolder_mounts (kernel_group_id, vfolder_id, subpath, mount_destination, mount_perm)
			SELECT id, @vfolder, '.', '/home/work/other', 'ro' FROM kernel_groups WHERE session_id = @session`,
			pgx.NamedArgs{"vfolder": unrecorded, "session": id})
	})
	got, err := newStore(t, e).KernelRequests(ctx, []entity.SessionID{sid(id)})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].RegistryID == nil || got[0].RegistryID.UUID() != registry {
		t.Fatalf("requests = %+v, want one with the registry %s", got, registry)
	}
	mounts := got[0].Mounts
	if len(mounts) != 2 || mounts[0].VolumeID == nil || mounts[0].VolumeID.UUID() != volume || mounts[1].VolumeID == nil || mounts[1].VolumeID.UUID() != volume {
		t.Fatalf("mounts = %+v, want two on the volume %s", mounts, volume)
	}
	if mounts[0].Destination != "/home/work/data" || mounts[0].VolumePath != "ab/cd/data" {
		t.Errorf("mount with a recorded path = %+v, want the path ab/cd/data", mounts[0])
	}
	if mounts[1].Destination != "/home/work/other" || mounts[1].VolumePath != "" {
		t.Errorf("mount with no recorded path = %+v, want an empty path", mounts[1])
	}
}

// KernelRequests carry the whole devices of the kernel group and the memory of the smallest
// device the agent of the kernel has.
func TestKernelRequestsCarryTheWholeDevicesOfTheGroup(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	id, kernel := e.AddSession(e.GroupA, "devices")
	waiting(t, e, stay{session: id, kernel: kernel, state: "creating", age: time.Second})
	if _, err := e.Pool.Exec(t.Context(), `UPDATE kernel_groups SET cuda_devices = 2 WHERE session_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO agent_devices (agent_id, driver, pool, device_name, memory, gone_at)
			VALUES (@agent, 'd', 'p', 'large', 80, NULL), (@agent, 'd', 'p', 'small', 40, NULL), (@agent, 'd', 'p', 'gone', 20, now())`,
			pgx.NamedArgs{"agent": agentA()})
	})
	got, err := newStore(t, e).KernelRequests(t.Context(), []entity.SessionID{sid(id)})
	if err != nil || len(got) != 1 || got[0].CudaDevices != 2 || got[0].CudaDeviceMemory != 40 {
		t.Fatalf("requests = %+v, %v, want one that asks for 2 devices of 40", got, err)
	}
}

// KernelRequests carry the domain, owner and resource group of the session, and the deployment of
// a replica session only.
func TestKernelRequestsCarryTheScopeOfTheSession(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	plain, plainKernel := e.AddSession(e.GroupA, "plain")
	replica, replicaKernel := e.AddSession(e.GroupA, "replica")
	waiting(t, e, stay{session: plain, kernel: plainKernel, state: "creating", age: time.Second})
	waiting(t, e, stay{session: replica, kernel: replicaKernel, state: "creating", age: time.Second})
	deployment, replicaID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO replicas (id, deployment_id, replica_group_id, state, state_changed_at) VALUES (@replica, @deployment, gen_random_uuid(), 'running', now())`,
			pgx.NamedArgs{"replica": replicaID, "deployment": deployment})
		e.Exec(tx, `UPDATE sessions SET replica_id = @replica WHERE id = @session`, pgx.NamedArgs{"replica": replicaID, "session": replica})
	})
	got, err := newStore(t, e).KernelRequests(t.Context(), []entity.SessionID{sid(plain), sid(replica)})
	if err != nil || len(got) != 2 {
		t.Fatalf("requests = %+v, %v, want two", got, err)
	}
	for _, r := range got {
		if r.DomainID.UUID() != e.Domain || r.OwnerID == nil || r.OwnerID.UUID() != e.User || r.ResourceGroupID.UUID() != e.GroupA || r.ProjectID.UUID() != e.Project {
			t.Errorf("request %s = domain %s owner %v resource group %s, want %s %s %s", r.SessionName, r.DomainID, r.OwnerID, r.ResourceGroupID, e.Domain, e.User, e.GroupA)
		}
		isReplica := r.SessionID.UUID() == replica
		if isReplica != (r.DeploymentID != nil) || (isReplica && r.DeploymentID.UUID() != deployment) {
			t.Errorf("request %s deployment = %v, want %s only for the replica session", r.SessionName, r.DeploymentID, deployment)
		}
	}
}

// A session whose owner was deleted has no owner in its request.
func TestKernelRequestsOfASessionWithoutAnOwnerHaveNone(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	id, kernel := e.AddSession(e.GroupA, "orphan")
	waiting(t, e, stay{session: id, kernel: kernel, state: "creating", age: time.Second})
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE sessions SET user_id = NULL WHERE id = @session`, pgx.NamedArgs{"session": id})
	})
	got, err := newStore(t, e).KernelRequests(t.Context(), []entity.SessionID{sid(id)})
	if err != nil || len(got) != 1 || got[0].OwnerID != nil || got[0].DomainID.UUID() != e.Domain {
		t.Fatalf("requests = %+v, %v, want one with no owner in the domain %s", got, err, e.Domain)
	}
}

// KernelRequests carry the device the kernel was placed for: a model with its names, a memory of
// devices with no model name, or nothing.
func TestKernelRequestsCarryTheSettledDevice(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	ids := map[string]uuid.UUID{}
	for _, name := range []string{"model", "unnamed", "unsettled"} {
		id, kernel := e.AddSession(e.GroupA, name)
		waiting(t, e, stay{session: id, kernel: kernel, state: "creating", age: time.Second})
		ids[name] = id
	}
	model := uuid.Must(uuid.NewV7())
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO device_models (id, display_name, memory) VALUES (@model, 'H100', 80)`, pgx.NamedArgs{"model": model})
		e.Exec(tx, `INSERT INTO device_model_names (driver, model_name, memory, device_model_id)
			VALUES ('gpu.nvidia.com', 'b', 80, @model), ('gpu.nvidia.com', 'a', 80, @model), ('gpu.example.com', 'c', 80, @model)`, pgx.NamedArgs{"model": model})
		e.Exec(tx, `UPDATE kernels SET device_model_id = @model, device_memory = 80 WHERE session_id = @session`, pgx.NamedArgs{"model": model, "session": ids["model"]})
		e.Exec(tx, `UPDATE kernels SET device_memory = 40 WHERE session_id = @session`, pgx.NamedArgs{"session": ids["unnamed"]})
	})
	got, err := newStore(t, e).KernelRequests(t.Context(), []entity.SessionID{sid(ids["model"]), sid(ids["unnamed"]), sid(ids["unsettled"])})
	if err != nil || len(got) != 3 {
		t.Fatalf("requests = %+v, %v, want three", got, err)
	}
	want := map[string]*session.KernelDevice{
		"model": {Memory: 80, Model: &session.KernelDeviceModel{Names: []session.DeviceModelName{
			{Driver: "gpu.example.com", Name: "c"}, {Driver: "gpu.nvidia.com", Name: "a"}, {Driver: "gpu.nvidia.com", Name: "b"},
		}}},
		"unnamed":   {Memory: 40},
		"unsettled": nil,
	}
	for _, r := range got {
		if !reflect.DeepEqual(r.Device, want[r.SessionName]) {
			t.Errorf("device of %s = %+v, want %+v", r.SessionName, r.Device, want[r.SessionName])
		}
	}
}

// KernelRequests carry the health check of the revision for the main kernel of a replica session
// only.
func TestKernelRequestsCarryTheHealthCheckOfTheRevision(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	plain, plainKernel := e.AddSession(e.GroupA, "plain")
	replica, replicaKernel := e.AddSession(e.GroupA, "replica")
	waiting(t, e, stay{session: plain, kernel: plainKernel, state: "creating", age: time.Second})
	waiting(t, e, stay{session: replica, kernel: replicaKernel, state: "creating", age: time.Second})
	revision, replicaID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `SET LOCAL session_replication_role = replica`, pgx.NamedArgs{})
		e.Exec(tx, `INSERT INTO deployment_revisions (id, deployment_id, revision_number, termination_grace_period, health_check_port,
				health_check_path, health_check_interval, health_check_max_retries, health_check_initial_delay,
				health_check_max_wait_time, health_check_expected_status_code)
			VALUES (@revision, gen_random_uuid(), 1, 0, 8000, '/ready', 5, 3, 30, 15, 204)`, pgx.NamedArgs{"revision": revision})
		e.Exec(tx, `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at)
			VALUES (@replica, gen_random_uuid(), gen_random_uuid(), @revision, 'running', now())`,
			pgx.NamedArgs{"replica": replicaID, "revision": revision})
		e.Exec(tx, `UPDATE sessions SET replica_id = @replica WHERE id = @session`, pgx.NamedArgs{"replica": replicaID, "session": replica})
		e.Exec(tx, `WITH g AS (INSERT INTO kernel_groups (session_id, role, replica_count, image_name, architecture)
				VALUES (@session, 'sub', 2, 'img', 'x86_64') RETURNING id)
			INSERT INTO kernels (session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, agent_id, state, state_changed_at, updated_at)
			SELECT @session, g.id, n + 2, n, 'sub' || (n + 1), @agent, 'creating', now(), now() FROM g, generate_series(0, 1) n`,
			pgx.NamedArgs{"session": replica, "agent": agentA()})
	})
	got, err := newStore(t, e).KernelRequests(t.Context(), []entity.SessionID{sid(plain), sid(replica)})
	if err != nil || len(got) != 4 {
		t.Fatalf("requests = %+v, %v, want four", got, err)
	}
	want := session.HealthCheck{Port: 8000, Path: "/ready", Interval: 5, MaxRetries: 3, InitialDelay: 30, MaxWaitTime: 15, ExpectedStatusCode: 204}
	for _, r := range got {
		switch {
		case r.SessionID.UUID() == plain && r.HealthCheck != nil:
			t.Errorf("the plain session has the health check %+v", r.HealthCheck)
		case r.ClusterRole == "sub" && r.HealthCheck != nil:
			t.Errorf("the kernel %s has the health check %+v", r.ClusterHostname, r.HealthCheck)
		case r.SessionID.UUID() == replica && r.ClusterRole == "main" && (r.HealthCheck == nil || *r.HealthCheck != want):
			t.Errorf("the main kernel of the replica has the health check %+v, want %+v", r.HealthCheck, want)
		}
	}
}

// KernelRequests carry the ports of the revision, in their order, for the main kernel of a replica
// that declared them when it was made.
func TestKernelRequestsCarryTheRevisionPortsOfAReplica(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	declared, declaredKernel := e.AddSession(e.GroupA, "declared")
	earlier, earlierKernel := e.AddSession(e.GroupA, "earlier")
	waiting(t, e, stay{session: declared, kernel: declaredKernel, state: "creating", age: time.Second})
	waiting(t, e, stay{session: earlier, kernel: earlierKernel, state: "creating", age: time.Second})
	revision := uuid.Must(uuid.NewV7())
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `SET LOCAL session_replication_role = replica`, pgx.NamedArgs{})
		e.Exec(tx, `INSERT INTO deployment_revisions (id, deployment_id, revision_number, termination_grace_period)
			VALUES (@revision, gen_random_uuid(), 1, 0)`, pgx.NamedArgs{"revision": revision})
		e.Exec(tx, `INSERT INTO deployment_revision_ports (deployment_revision_id, position, port, protocol)
			VALUES (@revision, 1, 8000, 'http'), (@revision, 0, 9000, 'http')`, pgx.NamedArgs{"revision": revision})
		for session, ports := range map[uuid.UUID]bool{declared: true, earlier: false} {
			replica := uuid.Must(uuid.NewV7())
			e.Exec(tx, `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, ports_declared)
				VALUES (@replica, gen_random_uuid(), gen_random_uuid(), @revision, 'running', now(), @ports)`,
				pgx.NamedArgs{"replica": replica, "revision": revision, "ports": ports})
			e.Exec(tx, `UPDATE sessions SET replica_id = @replica WHERE id = @session`, pgx.NamedArgs{"replica": replica, "session": session})
		}
		e.Exec(tx, `WITH g AS (INSERT INTO kernel_groups (session_id, role, replica_count, image_name, architecture)
				VALUES (@session, 'sub', 1, 'img', 'x86_64') RETURNING id)
			INSERT INTO kernels (session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, agent_id, state, state_changed_at, updated_at)
			SELECT @session, g.id, 2, 0, 'sub1', @agent, 'creating', now(), now() FROM g`,
			pgx.NamedArgs{"session": declared, "agent": agentA()})
	})
	got, err := newStore(t, e).KernelRequests(t.Context(), []entity.SessionID{sid(declared), sid(earlier)})
	if err != nil || len(got) != 3 {
		t.Fatalf("requests = %+v, %v, want three", got, err)
	}
	for _, r := range got {
		var want []int32
		if r.SessionID.UUID() == declared && r.ClusterRole == "main" {
			want = []int32{9000, 8000}
		}
		if !slices.Equal(r.RevisionPorts, want) || len(r.PreopenPorts) != 0 {
			t.Errorf("the kernel %s of %s has the revision ports %v and preopen ports %v, want %v and none",
				r.ClusterRole, r.SessionName, r.RevisionPorts, r.PreopenPorts, want)
		}
	}
}

// KernelRequests carry the metrics endpoint of the revision for the main kernel of a replica, and
// for no other kernel.
func TestKernelRequestsCarryTheMetricsEndpointOfAReplica(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	plain, plainKernel := e.AddSession(e.GroupA, "plain")
	served, servedKernel := e.AddSession(e.GroupA, "served")
	silent, silentKernel := e.AddSession(e.GroupA, "silent")
	waiting(t, e, stay{session: plain, kernel: plainKernel, state: "creating", age: time.Second})
	waiting(t, e, stay{session: served, kernel: servedKernel, state: "creating", age: time.Second})
	waiting(t, e, stay{session: silent, kernel: silentKernel, state: "creating", age: time.Second})
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `SET LOCAL session_replication_role = replica`, pgx.NamedArgs{})
		for session, port := range map[uuid.UUID]*int32{served: new(int32(8000)), silent: nil} {
			var path *string
			if port != nil {
				path = new("/engine/metrics")
			}
			revision, replica := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
			e.Exec(tx, `INSERT INTO deployment_revisions (id, deployment_id, revision_number, termination_grace_period, metrics_port, metrics_path)
				VALUES (@revision, gen_random_uuid(), 1, 0, @port, @path)`, pgx.NamedArgs{"revision": revision, "port": port, "path": path})
			e.Exec(tx, `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at)
				VALUES (@replica, gen_random_uuid(), gen_random_uuid(), @revision, 'running', now())`,
				pgx.NamedArgs{"replica": replica, "revision": revision})
			e.Exec(tx, `UPDATE sessions SET replica_id = @replica WHERE id = @session`, pgx.NamedArgs{"replica": replica, "session": session})
		}
		e.Exec(tx, `WITH g AS (INSERT INTO kernel_groups (session_id, role, replica_count, image_name, architecture)
				VALUES (@session, 'sub', 1, 'img', 'x86_64') RETURNING id)
			INSERT INTO kernels (session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, agent_id, state, state_changed_at, updated_at)
			SELECT @session, g.id, 2, 0, 'sub1', @agent, 'creating', now(), now() FROM g`,
			pgx.NamedArgs{"session": served, "agent": agentA()})
	})
	got, err := newStore(t, e).KernelRequests(t.Context(), []entity.SessionID{sid(plain), sid(served), sid(silent)})
	if err != nil || len(got) != 4 {
		t.Fatalf("requests = %+v, %v, want four", got, err)
	}
	want := metricsendpoint.Endpoint{Port: 8000, Path: "/engine/metrics"}
	for _, r := range got {
		if r.SessionID.UUID() != served || r.ClusterRole != "main" {
			if r.Metrics != nil {
				t.Errorf("the kernel %s of %s has the metrics endpoint %+v", r.ClusterRole, r.SessionName, r.Metrics)
			}
		} else if r.Metrics == nil || *r.Metrics != want {
			t.Errorf("the main kernel of the replica has the metrics endpoint %+v, want %+v", r.Metrics, want)
		}
	}
}

// KernelRequests carry the type of the session, the runtime path of the image and, for the main
// kernel, the apps of the session.
func TestKernelRequestsCarryTheSessionTypeAndTheApps(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	id, kernel := e.AddSession(e.GroupA, "apps")
	waiting(t, e, stay{session: id, kernel: kernel, state: "creating", age: time.Second})
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `WITH r AS (INSERT INTO container_registries (registry_name, url, type) VALUES ('apps', 'https://apps.example.com', 'docker') RETURNING id),
			n AS (INSERT INTO container_registry_namespaces (registry_id, namespace) SELECT id, 'lib' FROM r RETURNING id),
			i AS (INSERT INTO images (name, registry, project, image, tag, namespace_id, architecture, config_digest, size_bytes, type, labels)
				SELECT 'apps', 'registry.example.com', 'lib', 'apps', 'latest', n.id, 'x86_64', repeat('a', 72), 1, 'COMPUTE',
					'{"ai.backend.runtime-path": "/usr/bin/python"}'::json FROM n RETURNING id)
			UPDATE kernel_groups SET image_id = (SELECT id FROM i) WHERE session_id = @session`, pgx.NamedArgs{"session": id})
		e.Exec(tx, `INSERT INTO session_apps (session_id, name, protocol, port) VALUES (@session, 'ttyd', 'http', 7681), (@session, 'sshd', 'tcp', 2200)`,
			pgx.NamedArgs{"session": id})
	})
	got, err := newStore(t, e).KernelRequests(t.Context(), []entity.SessionID{sid(id)})
	if err != nil || len(got) != 1 {
		t.Fatalf("requests = %+v, %v, want one", got, err)
	}
	want := []session.App{{Name: "sshd", Protocol: session.AppTCP, Port: 2200}, {Name: "ttyd", Protocol: session.AppHTTP, Port: 7681}}
	if got[0].SessionType != session.KindInteractive || got[0].RuntimePath != "/usr/bin/python" || !slices.Equal(got[0].Apps, want) {
		t.Errorf("request = type %q, runtime path %q, apps %+v", got[0].SessionType, got[0].RuntimePath, got[0].Apps)
	}
	if got[0].RunsImageCommand || got[0].ImageCommand != nil {
		t.Errorf("a kernel group made with no choice runs the command of the image: %v", got[0].RunsImageCommand)
	}
	if _, err := e.Pool.Exec(t.Context(), `UPDATE kernel_groups SET runs_image_command = true, image_command = '{serve,-v}' WHERE session_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	got, err = newStore(t, e).KernelRequests(t.Context(), []entity.SessionID{sid(id)})
	if err != nil || len(got) != 1 || !got[0].RunsImageCommand || !slices.Equal(got[0].ImageCommand, []string{"serve", "-v"}) {
		t.Errorf("requests of a group that runs the command of the image = %d, %v", len(got), err)
	}

	for overrides, path := range map[string]string{
		`{"ai.backend.runtime-path": "/opt/python"}`: "/opt/python",
		`{"ai.backend.runtime-path": null}`:          "",
	} {
		if _, err := e.Pool.Exec(t.Context(), `UPDATE images SET label_overrides = $1 WHERE name = 'apps'`, overrides); err != nil {
			t.Fatal(err)
		}
		got, err = newStore(t, e).KernelRequests(t.Context(), []entity.SessionID{sid(id)})
		if err != nil || len(got) != 1 || got[0].RuntimePath != path {
			t.Errorf("requests with the overrides %s = %+v, %v, want the runtime path %q", overrides, got, err, path)
		}
	}

	if _, err := e.Pool.Exec(t.Context(), `UPDATE kernel_groups SET role = 'sub' WHERE session_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	got, err = newStore(t, e).KernelRequests(t.Context(), []entity.SessionID{sid(id)})
	if err != nil || len(got) != 1 || len(got[0].Apps) != 0 {
		t.Errorf("requests of a kernel other than the main one = %+v, %v, want no app", got, err)
	}
}
