package migrate_test

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

const deviceInformation = "device_information"

// The ids of the rows of seedKernel.
const (
	dAgent   = "0192a1b2-0000-7000-8000-000000000901"
	dAgent2  = "0192a1b2-0000-7000-8000-000000000902"
	dSession = "0192a1b2-0000-7000-8000-000000000903"
	dGroup   = "0192a1b2-0000-7000-8000-000000000904"
	dKernel  = "0192a1b2-0000-7000-8000-000000000905"
	dModel   = "0192a1b2-0000-7000-8000-000000000906"
	dMIG     = "0192a1b2-0000-7000-8000-000000000907"
)

// seedKernel inserts a fake execution environment, two agents and a session with one kernel on
// the first agent. The foreign keys are off while they are inserted.
func seedKernel(t *testing.T, db *sql.DB) {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, query := range []string{
		`SET LOCAL session_replication_role = replica`,
		`INSERT INTO public.execution_environments (name, kind) VALUES ('env', 'fake')`,
		`INSERT INTO public.agents (id, name, resource_group_id, version, architecture) VALUES
			('` + dAgent + `', 'a1', '` + dGroup + `', '1', 'x86_64'), ('` + dAgent2 + `', 'a2', '` + dGroup + `', '1', 'x86_64')`,
		`INSERT INTO public.sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
			VALUES ('` + dSession + `', 's', 'interactive', 0, 1, '` + dGroup + `', '` + dGroup + `', 'running', 'strict', '{}', 'running', now(), now())`,
		`INSERT INTO public.kernel_groups (id, session_id, role, replica_count) VALUES ('` + dGroup + `', '` + dSession + `', 'main', 1)`,
		`INSERT INTO public.kernels (id, session_id, kernel_group_id, agent_id, cluster_idx, local_rank, cluster_hostname, state, state_changed_at, updated_at)
			VALUES ('` + dKernel + `', '` + dSession + `', '` + dGroup + `', '` + dAgent + `', 1, 0, 'main1', 'running', now(), now())`,
	} {
		if _, err := tx.ExecContext(t.Context(), query); err != nil {
			t.Fatalf("%v\n%s", err, query)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// deviceDB is a database with every migration, the rows of seedKernel and one device model.
func deviceDB(t *testing.T) *sql.DB {
	t.Helper()
	db := migrate.Open(dbtest.New(t).Config().ConnConfig)
	t.Cleanup(func() { _ = db.Close() })
	seedKernel(t, db)
	exec(t, db, `INSERT INTO public.device_models (id, vendor, display_name, memory) VALUES ($1, 'NVIDIA', 'H100', 80)`, dModel)
	return db
}

// device is a device of dModel; an empty uuid is NULL, gone sets gone_at.
type device struct {
	agent, uuid, name string
	gone              bool
}

func addDevice(t *testing.T, db *sql.DB, d device) error {
	t.Helper()
	_, err := db.ExecContext(t.Context(), `INSERT INTO public.agent_devices (agent_id, device_model_id, device_uuid, driver, pool, device_name, memory, gone_at)
		VALUES ($1, $2, NULLIF($3, ''), 'gpu.nvidia.com', 'node', $4, 80, CASE WHEN $5 THEN now() END)`, d.agent, dModel, d.uuid, d.name, d.gone)
	return err
}

func addKernelDevice(t *testing.T, db *sql.DB, uuid string) {
	t.Helper()
	exec(t, db, `INSERT INTO public.kernel_devices (kernel_id, agent_device_id, memory)
		SELECT $1::uuid, id, 80 FROM public.agent_devices WHERE device_uuid = $2`, dKernel, uuid)
}

// wantRefused fails unless err is a violation of the constraint.
func wantRefused(t *testing.T, err error, constraint string) {
	t.Helper()
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	if !ok || pgErr.ConstraintName != constraint {
		t.Errorf("error = %v, want a violation of %s", err, constraint)
	}
}

func deleteRow(t *testing.T, db *sql.DB, table, id string) error {
	t.Helper()
	_, err := db.ExecContext(t.Context(), `DELETE FROM public.`+table+` WHERE id = $1`, id)
	return err
}

func TestDeviceInformationKeepsTheRows(t *testing.T) {
	t.Parallel()
	db := migrate.Open(migrationtest.NewFrom(t, migrationFiles(t, deviceInformation, false)).Config().ConnConfig)
	t.Cleanup(func() { _ = db.Close() })
	seedKernel(t, db)
	// Without the added columns, a row reads the same before and after.
	const rows = `SELECT string_agg(r, E'\n' ORDER BY r) FROM (
		SELECT (to_jsonb(a) - '{device_model_id,device_memory}'::text[])::text AS r FROM public.kernels a
		UNION ALL SELECT to_jsonb(a)::text FROM public.agents a
		UNION ALL SELECT (to_jsonb(a) - '{gpu_model_attribute,gpu_generation_attribute,gpu_uuid_attribute}'::text[])::text FROM public.execution_environments a) x`
	before := queryText(t, db, rows)

	upOK(t, db, deviceInformation)

	wantText(t, db, before, rows)
	wantText(t, db, "0", `SELECT count(*)::text FROM public.kernels WHERE device_model_id IS NOT NULL OR device_memory IS NOT NULL`)
}

func TestTheDevicesOfANodeAreIdentifiedByUUIDOrLocation(t *testing.T) {
	t.Parallel()
	db := deviceDB(t)
	add := func(d device) {
		t.Helper()
		if err := addDevice(t, db, d); err != nil {
			t.Fatalf("add %+v: %v", d, err)
		}
	}
	add(device{dAgent, "GPU-1", "gpu-0", true})
	// A replaced device at the same location, and the same UUID on another node.
	add(device{dAgent, "GPU-2", "gpu-0", false})
	add(device{dAgent2, "GPU-1", "gpu-0", false})
	wantRefused(t, addDevice(t, db, device{dAgent, "GPU-1", "gpu-1", false}), "uq_agent_devices_agent_id_device_uuid")

	// A device without a UUID is its location, gone or not; another location is another device.
	add(device{dAgent, "", "gpu-0", true})
	add(device{dAgent, "", "gpu-1", false})
	wantRefused(t, addDevice(t, db, device{dAgent, "", "gpu-0", false}), "uq_agent_devices_location_without_uuid")

	_, err := db.ExecContext(t.Context(), `INSERT INTO public.agent_devices (agent_id, device_uuid, driver, pool, device_name, memory)
		VALUES ($1, '', 'd', 'p', 'n', 1)`, dAgent)
	wantRefused(t, err, "ck_agent_devices_device_uuid")
}

func TestOneDeviceModelForADriverNameAndMemory(t *testing.T) {
	t.Parallel()
	db := deviceDB(t)
	const insert = `INSERT INTO public.device_model_names (driver, model_name, memory, device_model_id) VALUES ('gpu.nvidia.com', 'H100', $1, $2)`
	exec(t, db, insert, 80, dModel)
	// A MIG device of the same name is another model, of another memory.
	exec(t, db, `INSERT INTO public.device_models (id, vendor, display_name, memory) VALUES ($1, 'NVIDIA', 'H100', 10)`, dMIG)
	exec(t, db, insert, 10, dMIG)
	_, err := db.ExecContext(t.Context(), insert, 80, dModel)
	wantRefused(t, err, "pk_device_model_names")

	// The memory of a name is that of its model.
	_, err = db.ExecContext(t.Context(), insert, 40, dModel)
	wantRefused(t, err, "fk_device_model_names_device_model_id_device_models")

	// The names go with their model.
	if err := deleteRow(t, db, "device_models", dModel); err != nil {
		t.Fatal(err)
	}
	wantText(t, db, "10", `SELECT string_agg(trim_scale(memory)::text, ',') FROM public.device_model_names`)
}

func TestADeviceModelInUseIsNotDeleted(t *testing.T) {
	t.Parallel()
	db := deviceDB(t)
	if err := addDevice(t, db, device{dAgent, "GPU-1", "gpu-0", false}); err != nil {
		t.Fatal(err)
	}
	wantRefused(t, deleteRow(t, db, "device_models", dModel), "fk_agent_devices_device_model_id_device_models")

	exec(t, db, `DELETE FROM public.agent_devices`)
	exec(t, db, `UPDATE public.kernels SET device_model_id = $1, device_memory = 80 WHERE id = $2`, dModel, dKernel)
	wantRefused(t, deleteRow(t, db, "device_models", dModel), "fk_kernels_device_model_id_device_models")
}

func TestTheMemoryOfADeviceAndAKernelIsThatOfTheModel(t *testing.T) {
	t.Parallel()
	db := deviceDB(t)
	_, err := db.ExecContext(t.Context(), `INSERT INTO public.agent_devices (agent_id, device_model_id, driver, pool, device_name, memory)
		VALUES ($1, $2, 'd', 'p', 'n', 40)`, dAgent, dModel)
	wantRefused(t, err, "fk_agent_devices_device_model_id_device_models")
	_, err = db.ExecContext(t.Context(), `UPDATE public.kernels SET device_model_id = $1, device_memory = 40 WHERE id = $2`, dModel, dKernel)
	wantRefused(t, err, "fk_kernels_device_model_id_device_models")
}

func TestTheVendorOfADeviceModelMayBeUnknown(t *testing.T) {
	t.Parallel()
	db := deviceDB(t)
	const insert = `INSERT INTO public.device_models (vendor, display_name, memory) VALUES ($1, 'A100', 40)`
	exec(t, db, insert, nil)
	_, err := db.ExecContext(t.Context(), insert, "")
	wantRefused(t, err, "ck_device_models_vendor")
}

func TestAKernelWithADeviceModelHasADeviceMemory(t *testing.T) {
	t.Parallel()
	db := deviceDB(t)
	_, err := db.ExecContext(t.Context(), `UPDATE public.kernels SET device_model_id = $1 WHERE id = $2`, dModel, dKernel)
	wantRefused(t, err, "ck_kernels_device_model_memory")
	// A device with no model name has a memory only.
	exec(t, db, `UPDATE public.kernels SET device_memory = 80 WHERE id = $1`, dKernel)
}

func TestTheRecordsOfAKernelGoWithItAndKeepTheirDevice(t *testing.T) {
	t.Parallel()
	db := deviceDB(t)
	for agent, uuid := range map[string]string{dAgent: "GPU-1", dAgent2: "GPU-2"} {
		if err := addDevice(t, db, device{agent, uuid, "gpu-0", false}); err != nil {
			t.Fatal(err)
		}
	}
	addKernelDevice(t, db, "GPU-1")
	_, err := db.ExecContext(t.Context(), `INSERT INTO public.kernel_devices (kernel_id, agent_device_id, memory)
		SELECT kernel_id, agent_device_id, memory FROM public.kernel_devices`)
	wantRefused(t, err, "uq_kernel_devices_kernel_id_agent_device_id")
	_, err = db.ExecContext(t.Context(), `DELETE FROM public.agent_devices WHERE device_uuid = 'GPU-1'`)
	wantRefused(t, err, "fk_kernel_devices_agent_device_id_agent_devices")

	// An agent without a record goes with its devices.
	if err := deleteRow(t, db, "agents", dAgent2); err != nil {
		t.Fatal(err)
	}
	wantText(t, db, "GPU-1", `SELECT string_agg(device_uuid, ',') FROM public.agent_devices`)

	if err := deleteRow(t, db, "kernels", dKernel); err != nil {
		t.Fatal(err)
	}
	wantText(t, db, "0", `SELECT count(*)::text FROM public.kernel_devices`)
}
