package main

import "fmt"

// The SQL of the made-up values of the bulk rows. Their shapes and sizes are the ones 26.10.3
// writes (paths under src/ai/backend/):
//   - manager/models/session/creators.py and kernel/creators.py: the columns of an enqueue
//   - manager/data/session/options.py (SessionStoredOptions, KernelGroup, SessionHandlerOptions)
//     and common/types.py (ResourceSlotEntry, MountInfoEntry, VFolderMount.to_json)
//   - manager/data/dotfile/types.py (DotfileBundle.to_internal_data) and the sudo toggle of
//     sokovan/scheduling_controller/preparers/specs/build_internal_data_rule.py: internal_data
//   - manager/repositories/scheduler/db_source/db_source.py: status, status_info, status_history
//     and status_data, the agent, and at RUNNING the container, ports, devices and kernel_host
//   - manager/event_dispatcher/handlers/kernel.py: container_log
//   - agent/stats.py (Metric.to_serializable_dict): last_stat. 26.10.3 does not write it; a
//     database of an earlier release holds it.
//   - common/types.py (ServicePort) and manager/data/session/types.py (SubStepResult)

// randomText is the SQL of 32*blocks hex characters that differ by seed, an SQL expression, so
// that PostgreSQL does not compress a long value away.
func randomText(seed string, blocks int) string {
	return fmt.Sprintf("(SELECT string_agg(md5(%s::text || '-' || b), '') FROM generate_series(1, %d) AS b)", seed, blocks)
}

// bulkHistory is the status history of a session or a kernel that ran and ended, from the SQL of
// the times it was created and ended.
func bulkHistory(created, ended string) string {
	return fmt.Sprintf(`jsonb_build_object('PENDING', %[1]s, 'SCHEDULED', %[1]s + interval '1 second',
    'PREPARING', %[1]s + interval '2 seconds', 'PULLING', %[1]s + interval '3 seconds',
    'PREPARED', %[1]s + interval '20 seconds', 'CREATING', %[1]s + interval '21 seconds',
    'RUNNING', %[1]s + interval '30 seconds', 'TERMINATING', %[2]s - interval '5 seconds', 'TERMINATED', %[2]s)`,
		created, ended)
}

// bulkEnviron is the environment of a kernel group as v1 stores it in the session and its options.
const bulkEnviron = `'{"LANG": "en_US.UTF-8", "BACKEND_MODEL_NAME": "made-up", "BULK": "1", "TZ": "Asia/Seoul"}'::jsonb`

// bulkInterpolation is the interpolation of a session and the service_interpolation of its
// kernels, the default of its resource group (common/config.py, ServiceArgumentInterpolation).
const bulkInterpolation = `'{"delimiters": [{"start": "${{", "end": "}}"}]}'::jsonb`

// bulkKernelGroup is one element of options.kernel_groups, from the SQL of its role, its number
// of replicas, the image id and the mounts.
func bulkKernelGroup(role, replicas, imageID, mounts string) string {
	return fmt.Sprintf(`jsonb_build_object('role', %s, 'replica_count', %s, 'preopen_ports', '[]'::jsonb,
    'depends_on_roles', '[]'::jsonb, 'failure_policy', 'strict', 'execution_spec', jsonb_build_object(
        'resource_input', jsonb_build_object('image_id', %s,
            'resources', '[{"resource_type": "cpu", "quantity": "2"}, {"resource_type": "mem", "quantity": "1073741824"}]'::jsonb,
            'resource_opts', '{"shmem": "67108864"}'::jsonb),
        'environ', %s, 'mounts', %s, 'startup_command', null, 'bootstrap_script', null, 'starts_at', null,
        'batch_timeout_sec', null))`, role, replicas, imageID, bulkEnviron, mounts)
}

// bulkInternalData is internal_data of a kernel: the dotfiles and the ssh keypair of the user
// that ran it, from the SQL of the number of the user.
func bulkInternalData(owner string) string {
	return `jsonb_build_object('sudo_session_enabled', true, 'service_interpolation', ` + bulkInterpolation + `,
    'dotfiles', jsonb_build_array(jsonb_build_object('path', '.bashrc', 'perm', '644', 'data', 'export BULK=1' || chr(10))),
    'ssh_keypair', jsonb_build_object('public_key', 'ssh-rsa ' || ` + randomText(owner, 12) + `,
        'private_key', left('made-up-private-key-' || ` + randomText(owner, 52) + `, 1662)))`
}

// bulkServicePorts is the services of an interactive kernel.
const bulkServicePorts = `'[
{"name": "sshd", "protocol": "tcp", "container_ports": [2200], "host_ports": [30000], "is_inference": false},
{"name": "ttyd", "protocol": "http", "container_ports": [7681], "host_ports": [30001], "is_inference": false},
{"name": "jupyter", "protocol": "http", "container_ports": [8070], "host_ports": [30002], "is_inference": false},
{"name": "vscode", "protocol": "http", "container_ports": [8180], "host_ports": [30003], "is_inference": false}
]'::jsonb`

// bulkDevices is attached_devices of a kernel with one GPU share.
const bulkDevices = `'{"cuda": [{"device_id": "0", "model_name": "made-up GPU", "data": {"mem": 25769803776, "proc": 100}}]}'::jsonb`

// bulkStat is last_stat of a kernel.
const bulkStat = `(SELECT jsonb_object_agg(m.key, jsonb_build_object('current', '1234567', 'capacity', '8589934592', 'pct', '0.01',
    'unit_hint', 'count', 'stats.min', '0', 'stats.max', '2345678', 'stats.avg', '1234567'))
FROM unnest(ARRAY['cpu_util', 'cpu_used', 'mem', 'io_read', 'io_write', 'net_rx', 'net_tx', 'io_scratch_size']) AS m(key))`

// bulkLog is container_log of a kernel, about 2 KiB of lines, from the SQL of its number.
func bulkLog(n string) string {
	return `convert_to((SELECT string_agg('2026-01-01 00:00:00 INFO made-up log line ' || md5(` + n + `::text || '.' || b), chr(10))
    FROM generate_series(1, 25) AS b), 'UTF8')`
}
