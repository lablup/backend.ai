# Upgrading a database

What an operator needs to know that the header comment of the SQL file does not say. Read the header comment of each file that is applied too.

## Upgrading a database of `main`

`manager migrate up` takes over a database that alembic made only at the revision `c4f8a1d27e63`, the head of 26.10.3. It records `0001` as applied and runs `0002` onwards. At any other `alembic_version` it stops and changes nothing.

1. Read "Data that stops a migration" and "Conversions that cannot be undone" below.
2. Stop the manager and every other process of `main` that uses the database.
3. Back up the database. There is no way back to `main` but this backup. It does not hold the files of the vfolders: step 5 checks the ones the worker of `v2` deletes.
4. Upgrade the schema with 26.10.3: run `alembic upgrade head`.
5. Check that `SELECT version_num FROM alembic_version;` returns `c4f8a1d27e63`. Then check "Vfolders the worker deletes" and, to keep files, run its `UPDATE`.
6. Run `manager migrate up`. When it stops, the files before the one that stopped stay applied: fix what it names and run it again.
7. Start the processes of `v2`. Check "Vfolders the worker deletes" before you start the worker: a deleted file does not come back.

A database with tables but neither `alembic_version` nor a goose record is not taken over: `migrate up` fails at `0001`.

### Vfolders the worker deletes

The worker of `v2` deletes the folder of a `purging` vfolder, with its uploads in progress, as soon as it runs with the Storage Proxy of the volume.
Restoring the database backup does not bring the files back.

`0028` makes a vfolder of `main` `purging` when its `status` is `delete-ongoing` or `delete-error`, whoever it is shared with.
A `delete-pending` vfolder (in the trash) becomes `deleted`, and its files stay until a purge is requested.
A `purging` vfolder with an `unmanaged_path` keeps its directory, but the worker deletes its record and auto mounts.
The lists below show the `unmanaged_path` of these; where it is NULL, the worker deletes the files.

After step 5 and before `migrate up`, list them:

```sql
SELECT id, name, quota_scope_id, host, status, status_changed, NULLIF(unmanaged_path, '') AS unmanaged_path
FROM vfolders
WHERE status IN ('delete-ongoing', 'delete-error')
ORDER BY quota_scope_id, name;
```

After `migrate up` and before the worker starts, list them:

```sql
SELECT v.id, v.name, v.quota_scope_id, s.name AS volume, v.relative_path, v.deleted_at, v.unmanaged_path
FROM vfolders v
LEFT JOIN storage_volumes s ON s.id = v.storage_volume_id
WHERE v.state = 'purging'
ORDER BY v.quota_scope_id, v.name;
```

To keep their files, move them to the trash after step 5 and before `migrate up`, with the processes of `main` stopped:

```sql
UPDATE vfolders
SET status = 'delete-pending',
    name = CASE WHEN status = 'delete-error' THEN left(name, 91) || '_' || id ELSE name END
WHERE status IN ('delete-ongoing', 'delete-error') AND COALESCE(unmanaged_path, '') = '';
```

- Add `AND id IN (...)` to keep a part of them.
- To keep the records of the ones with an `unmanaged_path` too, remove the `unmanaged_path` condition.
- A `delete-error` vfolder takes its id as a name suffix, because another vfolder of the project may have its name.
- `main` may already have deleted some or all of the files.
- When you find one after `migrate up`, do not start the worker. Restore the backup, do steps 4 and 5, run the `UPDATE` and go on from step 6.

## Deployments of a Kubernetes environment

The worker runs the deployments of a resource group on a `kubernetes` execution environment as Kubernetes Deployments: one for each replica group, with no session.

Before you start a worker that does this:

1. Apply `deploy/k8s/rbac.yaml` to each cluster.
2. Apply the metrics and log Collector configuration of this version (`deploy/k8s/local/otel-collector-metrics.yaml` and `otel-collector.yaml`). With an earlier one, the series and lines of a replica without a session have no session id and no deployment label, so a query cannot reject them for a user who reads only some deployments.
3. Update the WebUI to a version that shows replicas without a session.
4. Upgrade every worker together.

A deployment that runs as sessions is moved by itself. The Deployment gets the replicas that the surge of the strategy leaves free, and a session ends as a replica gets ready, so the sessions of the deployment leave the session list.
A deployment that designates agents or asks a cluster of two or more containers is not moved: its sessions keep running, and a new one does not start and shows why.
A deployment of any other environment runs as sessions as before.

A new revision that asks a cluster of two or more containers is rejected once a worker recorded what the environment does. To find the deployments that are not moved:

```sql
SELECT d.id, d.name, max(r.cluster_size) AS cluster_size,
    ARRAY(SELECT a.agent_id FROM agent_deployment_relations a WHERE a.deployment_id = d.id) AS designated_agents
FROM deployments d
JOIN resource_groups g ON g.id = d.resource_group_id
JOIN execution_environments e ON e.id = g.execution_environment_id AND e.kind = 'kubernetes'
JOIN replica_groups p ON p.deployment_id = d.id AND p.state <> 'terminated'
JOIN deployment_revisions r ON r.id IN (p.current_revision_id, p.target_revision_id, d.target_revision_id)
WHERE d.desired_state = 'ready'
GROUP BY d.id, d.name
HAVING max(r.cluster_size) > 1
    OR EXISTS (SELECT 1 FROM agent_deployment_relations a WHERE a.deployment_id = d.id);
```

Once a worker moved a deployment, do not go back to a worker earlier than `9ab61a6927` (#18884): it does not read the mark of a moved replica group, so it makes sessions beside the Deployment that keeps running.

## Terminated deployments with an ingress

The purge of a terminated deployment is a conflict while it has an ingress. One that ended on v2 after `0124` and before terminations released them keeps it until its termination is requested again.

## Before the run

- A development database that applied `0119` when it added the permission USE (32) has to be made again: the file is empty now, reading a stored 32 through the API is an error and nothing removes the rows.
- `manager migrate up` does not stop the manager or the worker. Stop them before a run that applies a migration of the list below.
- Stop for: `0012`, `0013`, `0024` to `0031`, `0042`, `0057`, `0070`, `0079`, `0094`, `0096`, `0097`, `0100`, `0102`, `0103`, `0104`, `0106`, `0107`, `0108`, `0111`, `0112`, `0114`, `0116`, `0120`, `0122`, `0124`, `0131`, `0133`, `0134`, `0135`, `0136`, `0138`, `0139`, `0140`, `0143`, `0144`, `0146`, `0147`, `0150`, `0151`, `0152`, `0157`, `0158`, `0162`, `0163`.
- `0012` and `0013` lock large tables, and a running process does not find the renamed tables.
- `0097` locks `kernels`, a large table, until it commits: it adds columns, a foreign key and an index.
- `0100` locks `kernel_groups`, a large table, until it commits: it adds a column, a foreign key and an index.
- `0102` locks `deployment_revisions` and `model_revisions` until it commits: it adds a column, a foreign key and an index to each.
- `0103`: stop the manager and the worker. An old worker writes and reads the `agent_resources` GPU columns that `0103` drops. Start only the new ones after the run.
- `0103` from a database before `0097`: stop the manager and the worker when no session that asks for whole GPU devices is `preparing`. One that is left may end as failed; create it again.
- `0104` locks `sessions`, `deployment_revisions` and `model_revisions` until it commits: it adds columns, a foreign key and an index to each.
- `0107` locks `deployment_revisions` until it commits: it adds a column and a check.
- `0024` to `0031` change table names, columns and permission graph entity types.
- An old binary reads `auth_providers.role_cap` and `create_role`, which `0079` drops.
- `0094`: stop the manager. An old one registers or changes an execution environment without the relation of `0094`, so the two disagree. Start only the new manager after the run.
- `0144`: stop the manager and the worker. An old one reads and writes the stored values of deployment group components with `OpenToPublic` and `RoutePort` and takes no other version of them: an old worker rejects a converted component, and the new worker rejects the values an old manager writes. Start only the new ones after the run.
- `0146`: stop the manager. An old one reads and writes `deployment_revision_presets.open_to_public`, which `0146` drops. Start only the new manager after the run.
- `0147`: stop the manager. An old one does not write `users.email_ownership_verified`, so a user that its external login creates, with an email the IdP did not verify, is stored as the owner of the address. Start only the new manager after the run.
- `0096`: stop the manager and the worker. An old one reads `execution_environments.resource_group_id` and `node_pool_label`, which `0096` drops. Start only the new ones after the run.
- `0106`: stop the manager. An old one does not write the `public` link: a namespace it makes public has none, and the images of one it makes not public stay readable. Start only the new manager after the run. If an old one turned a namespace off after `0106`, save `is_global` false again on the new manager to remove the link. For one an old manager created or turned public, save `is_global` true again to link it.
- `0107`: stop the manager and the worker. An old worker does not read `deployment_revisions.cuda_devices`, so it makes a replica with no GPU for a revision of devices. Start only the new ones after the run.
- `0108` locks `model_revisions` until it commits: it adds a column and a check.
- `0108`: stop the manager and the worker. An old one does not read the device count of a stored deployment group component, so it makes, or rewrites in a device model merge, a component with no GPU. Start only the new ones after the run.
- `0111`: stop the manager and the worker. An old one does not write `model_revisions.model_definition_resolved`. Start only the new ones after the run.
- `0112`: stop the manager and the worker. An old worker mounts the model folder from the column and from the new mount, so twice. Start only the new ones after the run.
- `0114`: stop the manager and the worker. An old one decides a model deployment by the `model_deployment` node and makes that node for a new one. Start only the new ones after the run.
- `0116`: stop the worker. An old worker does not write `replicas.ports_declared`, and it stops the replicas a replacement adds over the replica count. Start only the new one after the run.
- `0120`: stop the manager and the worker. An old one reads the columns that `0120` drops. Start only the new ones after the run.
- `0122`: stop the manager. An old one creates a domain, a project or a user whose domain or project may use no ingress gateway group. Start only the new manager after the run. If an old one created any after `0122`, run the statements of the `Up` part of the file again in one transaction, after `0131` with the names `0131` gives: they link only those that may use no group.
- `0124`: stop the manager and the worker. An old one creates, changes or activates a deployment without its ingress frontend, and its purge of a deployment with one fails. Start only the new ones after the run.
- `0148` locks `sessions` (`ACCESS EXCLUSIVE`) while it adds a column with a constant default, and waits for the transactions that use the table. No process has to be stopped: an old one does not name the column, and a session it creates takes `true`.
- `0071`: apply `deploy/k8s/rbac.yaml` (the `networkpolicies` rule) before the new worker binary. Without it a kernel create is rejected.
- `0131`: stop the manager and the worker. An old one reads the tables `ingresses` and `ingress_groups` and writes the types `ingress` and `ingress_group`. The GraphQL and REST names change with it, so start the WebUI and other clients of the new names too.
- `0133`: stop the manager. An old one creates an ingress gateway in the global scope, where a domain or a project that may use its group does not read it.
- `0134`: stop the manager and the worker. An old one creates an ingress backend with no ingress, which fails, and its purge of a session or a deployment with an ingress fails. Start only the new ones after the run.
- `0135`: stop the manager and the worker. An old one writes the columns `open_to_public`, `route_port`, `route_changed_at` or `url` of `deployments`, which `0135` drops. Start only the new ones after the run.
- `0136`: stop the manager and the worker. An old one reads and writes `ingress_frontends.ingress_backend_id`, which `0136` drops. Start only the new ones after the run.
- `0138`: stop the manager and the worker. An old manager reads and writes `ingress_frontend_id` of `ingress_access_tokens` and `ingress_access_logins`, and `0138` drops it from the tokens and makes a login name its ingress too. An old worker deletes the ingress of a released last address, and its tokens with it. Start only the new ones after the run.
- `0139`: stop the manager and the worker. A share that is offered, accepted or withdrawn, or an ingress that is released, while the file runs can make it fail or be left out. It stops on no data.
- `0140`: stop the manager and the worker. An old manager issues and purges rows of `deployment_access_tokens`, which app requests do not read, and its reads and purges of ingress access tokens name `deployment_group_id`, which `0140` drops. An old worker fails to create a component with a dependency, and its delete of a component, like the group purge of an old manager, fails at the commit. Start only the new ones after the run.
- `0143`: stop the manager. An old one reads `deployment_access_tokens`, which `0143` drops, and one older than the removal of the old token API writes it too. Start only the new manager after the run.
- `0150`: stop the manager and the worker. An old one changes an ingress frontend or registers an ingress gateway without the ingress gateway scopes of the ingresses. Start only the new ones after the run.
- `0151`: stop the manager. An old one writes `routePort` into recipes, ignores `ingressFrontends` of a converted recipe and cannot read a recipe with an ingress gateway group reference. Start only the new manager after the run.
- `0152`: stop the manager. An old one ignores `ingressFrontends` of a session template: a session it creates from a template with an empty list does not specify one, so the start of an app may open an address. Start only the new manager after the run.
- `0157` locks `resource_allocations`, a large table, and `kernel_devices` until it commits: it adds a column, constraints and an index to each.
- `0158` locks `kernel_usage_records`, the largest table, until it commits: it adds a column, validates a check over every row and builds an index. It also locks `replicas`.
- `0162` locks `deployment_revisions` until it commits: it changes the type of a column and adds two checks.
- `0162`: stop the manager and the worker. A statement an old one prepared fails once after the type of `bootstrap_script` changes. Start only the new ones after the run.
- `0163` locks `deployment_revision_mounts` until it commits: it changes the type of two columns.
- `0163`: stop the manager and the worker. A statement an old one prepared fails once after the type of `mount_destination` and `subpath` changes. Start only the new ones after the run.

## After the run

- `0113` makes the default ingress gateway groups `default-public` and `default-authenticated` with no domain name, so an existing deployment cannot be reached. The three steps below, in this order, prepare the groups. `0124` gives each existing deployment with an HTTP port its ingress frontend in them.
  1. As a superadmin, set the wildcard domain of each of the two groups (GraphQL `updateIngressGatewayGroup`, REST `PATCH /v2/ingress-gateway-groups/{id}`). The search of ingress gateway groups by the default mark answers their ids (GraphQL `adminIngressGatewayGroups` with the filter `isDefault`, REST `POST /v2/ingress-gateway-groups/search` with `is_default`).
  2. Point a wildcard DNS record of each domain at the ingress gateway of its group. A group with ingress gateways in several clusters needs a DNS record for each hostname instead.
  3. Register the ingress gateway of each group on each cluster (GraphQL `adminCreateIngressGateway`, REST `POST /v2/ingress-gateways`).
- `0125`: a session created before it has no apps, and no step fills them. Create the session again to have them.
- `0124`: a new project, a personal project included, may use the default authenticated ingress gateway group. A public deployment with an HTTP port is invalid input there. After the default authenticated mark moves to another group, every new deployment with an HTTP port is invalid input in a project that may not use that group.
- `0124`: a public deployment of `main` whose route port is not HTTP gets no ingress frontend. To open it, add an address to the ingress of an HTTP port with `createIngressFrontend`, or make the ingress of an HTTP port with `createDeploymentIngress`.
- `0124`: `openToPublic`, `routePort` and `url` of a deployment are read from its ingress frontends; `0135` drops its columns of them.
  - A public deployment of `main` with no ingress frontend, one whose route port is not HTTP or one with no current and target revision, reads `openToPublic` false. So does a public one that was terminating or terminated on `main`.
  - `url` of an upgraded deployment is `null` until the worker writes the address of its ingress frontend. The address of `main` is not copied.
  - A deployment with no ingress frontend reads `routePort` `null`, one whose chosen route port is TCP included. That choice and the public setting are not kept, no activation gives it an ingress frontend, and no activation checks that the new revision has the chosen port. To open it to the public, add an ingress frontend in a public ingress gateway group with `createIngressFrontend`, or with `createDeploymentIngress` when the deployment has no ingress of the port.
- `0116`: the worker replaces every running replica of a revision that has ports, in steps of the rolling settings (the default ones for another strategy), so it needs room for the surge replicas. A new replica that finds no room on an agent waits with its session `pending`, and the serving replicas stay at the replica count less `max_unavailable` or more. If both settings round to zero, `max_unavailable` counts as 1, so a deployment of one replica does not serve until its new replica runs.
- The worker completes each revision made before a revision held its values from the session profiles, on a period (1 minute by default). A revision gets no new replica until it is complete; the running replicas stay. A profile mount the owner of the deployment may not use is left out. The history of the deployment, phase `complete_content:<revision id>`, names the mounts left out, and a failure row of that phase says why a revision cannot be completed.
- `0097`: no GPU is placed on a node while a GPU kernel on it has no recorded device. The worker records the devices of running kernels from their claims; a kernel it cannot record holds its node until it ends.
- `0046` moves `notification_channels.config` to `settings` and `secret`. `secret` is plaintext JSON until the secret re-encryption encrypts it.
- `0069`: a `users.totp_key` stored as plain text stays readable until the re-encryption pass encrypts it. No registration is reset.
- `0086` names in a `NOTICE` each `query_template` that may not be PromQL, or may not mean the same. It does not stop. Check those presets.

## Table grants and keys (`0059`)

- `storage_proxy_worker_keys`: grant `SELECT` and `INSERT` to the DB role of the worker only.
- A grant on all tables to the DB role of the API server must leave `storage_proxy_worker_keys` out.
- `storage_proxy_attempts`: grant `SELECT`, `INSERT` and `UPDATE` to the DB role of the worker.
- Install a key with `worker storage-proxy-key put --proxy <storage proxy id> --version <n> --key-file <path>` (base64, 32 bytes or more).
- A version that exists is rejected, so a rotation adds the next version. `worker storage-proxy-key list` prints the versions.
- `manager secrets reencrypt` does not cover `storage_proxy_worker_keys`.
- After the key encryption keys of the worker rotate, `put` each key again under a new version number, or keep the old key encryption key in the worker config until the keys are replaced.

## Data that stops a migration

The list is not complete. A migration that stops names what it found.

| Migration | Stops on | To pass |
|---|---|---|
| `0015` | A session or a kernel that is not `TERMINATED`, `ERROR` or `CANCELLED` (the count and up to 20 ids) | End every session with the previous version |
| `0018` | A shared memory size of a kernel that is not a number of bytes, a batch timeout below 0 or over 2147483647 | Correct the value and run it again |
| `0017` | A network of a project that does not exist, two networks of one reference name, a session group of a domain other than the one of its project | |
| `0021` | A session template with no spec, usable name or kernel image, an invalid session type, environment variable name or quantity, a cluster template with no node or a missing node template | Correct the template |
| `0024` | A host that does not hold `proxy:volume`, a volume name that is empty or over 64 characters, one volume name on two proxies, a JSON value or a status with no counterpart | |
| `0027` | A Reservoir revision that main stored with the id of the remote artifact | Delete the revision and scan the registry again |
| `0028` | A vfolder of a user whose `group` is empty or not the personal project, a mount permission or a status with no counterpart | |
| `0028` | A vfolder of a group whose project is empty or missing, an auto mount whose scope is not an existing project or user, a model card of a `delete-complete` vfolder | |
| `0029` | An `extra` key or a login with no place in v2, or a login over the size of the credential settings | |
| `0029` | Rows of one `registry_name` that differ in `url`, `type`, `ssl_verify` or server settings, a repeated `(registry_name, namespace)`, a `type` that main does not have | |
| `0029` | A row that points at a registry node by a foreign key that cannot be deferred | Remove the rows |
| `0032` | A slot type that is not `count`, `bytes`, `unique` or `unified` | Correct the value and run it again |
| `0034`, `0036`, `0038` | A slot that `resource_slot_types` does not have (policy, default kernel, preset) | |
| `0034` | A quantity that is not a number or is `10^18` or more, a user without a keypair when no keypair policy is the default | |
| `0034`, `0035` | A policy name made from more than one policy of main, or over 256 characters | |
| `0036` | A scheduler or an agent selector that is not registered | |
| `0036`, `0039` | A fair share weight of 0 or less | |
| `0036` | A fair share weight that is not a number | |
| `0038` | A preset slot of null | |
| `0042` | A project that has `dotfiles` and no `auto_generated_files` row | Create its auto generated files, or clear its `dotfiles` |
| `0042` to `0046` | A value the conversion cannot map | |
| `0047` to `0051` | Rows the file cannot convert (the count and up to 20 ids) | |
| `0079` | A ready admin user whose domain has no ready `domain_admin` role and cannot get one | See below |
| `0094` | A resource group with more than one execution environment (`fake` included) | Split the group, see below |
| `0096` | An execution environment whose resource group or node pool label differs from the cluster of the resource group | See below |
| `0110` | A vfolder of main whose `quota_scope_id` is not `user:<uuid>` or `project:<uuid>`, the uuid lowercase and with hyphens (the ids) | Correct the value and run it again |
| `0111` | A model deployment with no node in the permission graph | Add its `deployment` node, self own and govern rows, and the own and govern rows of its project and owner. With the node alone it passes, but both lose their permissions |
| `0114` | A `model_deployment` node with no `deployment` node of the same id (the ids) | Add the `deployment` node, self own and govern rows, and the own and govern rows of its project and owner |
| `0114` | A recipient with a pending or accepted entity share of both `deployment` and `model_deployment` of one id (the id and the two share ids) | Cancel or revoke one of the two shares and run it again |
| `0120` | A deployment revision with a model value that its model revision holds otherwise or not at all, or with no model revision (the count and up to 20 ids). The values are the runtime variant, the model folder, the definition path, the preset, the model definition, the preset values and, with a folder or a value that is not the default, the mount destination, subpath and permission | Write the value to its `model_revisions` row or `model_revision_preset_values`, or clear the column (the default for a mount column) or delete the preset value row, and run it again |
| `0134` | A row of the old type `ingress` (the table names), written by an old manager after `0131`: a graph node, permission, role, preset, share, label, entity field, entity extension, audit record or scope, history row, runtime object or observation, or notification delivery. A new manager that runs on a database migrated only up to `0131` also leaves audit records (`audit_log_scopes`) when it rejects an offer of a share of the type `ingress`. A database upgraded from `main` in one run has none | Change the type or kind to `ingress_gateway`, and the `action_name` of those audit records to the name `0131` gives, and run it again |
| `0134` | An ingress backend whose target has no row, or whose project or user has no graph node (the target ids) | Add the node with its self own and govern rows, or delete the backend and its frontends, and run it again |
| `0135` | A deployment that is not terminating, with an HTTP or preopen route port or a model with ports to fill, with `open_to_public` true or a `route_port` and no ingress frontend (the count and up to 20 ids) | See below |
| `0136` | An ingress frontend whose ingress backend has no row (the frontend ids), which only a write around the foreign key leaves | Delete the frontend and run it again |
| `0138` | An access token or login whose ingress frontend has no row (the row ids), which only a write around the foreign key leaves, or access tokens of one ingress with the same hash and different users (the token ids) | Delete the rows of the listed ids, keeping the token of one user, and run it again |
| `0140` | An ingress access token with the id of a deployment token to move, or with its hash on the same ingress (the token ids). The upgrade path does not make one | Delete the ingress access tokens that have the listed ids or hashes, and run it again |
| `0143` | A row of `deployment_access_tokens` written since `0140` applied, or up to 26 hours before it, that is not expired, of a deployment with an ingress frontend that is not releasing, with no ingress access token of its id (the count). An old manager writes one after `0140`, and app requests do not take it. One written before `0140` is a token it did not move or whose access token was removed since | Note the values of the rows that need a token, delete the rows, run it again, and create the tokens after the run (see below) |
| `0144` | A deployment group component whose stored values are not those of version 1 with a boolean `OpenToPublic`, an integer `RoutePort` of 1 to 65535 and `Ports` that are null or an array of objects with an integer `Port` of 1 to 65535 and a string `Protocol` (up to 20 ids). The upgrade path does not make one | Remove the listed components and add them again, or correct their `spec`, and run it again |
| `0144` | A `waiting` deployment group component, of a group that is `creating` or `ready` and is to be `ready`, whose `RoutePort` is not one of the ports of its revision, a revision with no port aside (up to 20 component ids, each with the port). The upgrade path does not make one | See below |
| `0144` | A `waiting` deployment group component, of a group that is `creating` or `ready` and is to be `ready`, with a public setting or a route port on an HTTP or preopen port, and no default ingress gateway group of the setting (up to 20 component ids, each with the purpose) | See below |
| `0146` | A deployment revision preset with a public setting and no default ingress gateway group of the setting (up to 20 preset ids, each with the purpose) | Set a default group of the listed purpose, or clear the setting of the listed presets (`UPDATE deployment_revision_presets SET open_to_public = NULL WHERE id IN (...)`, which makes them not specified), and run it again |
| `0150` | An ingress or an ingress gateway that the ingress is to join with no permission graph node (up to 20 pairs). The upgrade path does not make one | Add the node of the listed id (`ingress` or `ingress_gateway`) with its self own and govern rows, for an ingress also the own and govern rows of the project and the user of its target, for an ingress gateway also the own and govern rows of its ingress gateway group, and run it again. With the node alone it passes, but a role of the ingress gateway does not reach the ingress |
| `0151` | A recipe whose `routePort` becomes an ingress frontend and no default authenticated ingress gateway group (the recipe ids) | Set a default authenticated group, or remove `routePort` from the listed recipes, and run it again |

For `0135`, a deployment whose address a user removed with `purgeIngressFrontend` stops too.

1. Before you change a value, list the values and keep the result. No step brings them back.

```sql
SELECT d.id, d.name, d.open_to_public, d.route_port
FROM deployments d
LEFT JOIN replica_groups g ON g.id = d.primary_replica_group_id
WHERE d.state <> 'terminated' AND d.desired_state <> 'terminated'
  AND (d.open_to_public OR d.route_port IS NOT NULL)
  AND NOT EXISTS (
      SELECT 1 FROM ingress_backends b
      JOIN ingress_frontends f ON f.ingress_backend_id = b.id
      WHERE b.entity_type = 'deployment' AND b.entity_id = d.id)
  AND EXISTS (
      SELECT 1 FROM deployment_revisions v
      LEFT JOIN LATERAL (
          SELECT r.protocol FROM deployment_revision_ports r
          WHERE r.deployment_revision_id = v.id
          ORDER BY (r.port IS NOT DISTINCT FROM d.route_port) DESC, r.position
          LIMIT 1) p ON true
      WHERE (v.id = g.current_revision_id OR v.id = d.target_revision_id)
        AND (p.protocol IN ('http', 'preopen') OR (p.protocol IS NULL AND EXISTS (
            SELECT 1 FROM model_revisions m
            WHERE m.deployment_revision_id = v.id AND m.runtime_variant_id IS NOT NULL))))
ORDER BY d.id;
```

2. Clear the values of the deployments the error names, and run it again. The error names up to 20, so it may stop again.

```sql
UPDATE deployments SET open_to_public = false, route_port = NULL WHERE id IN (...);
```

3. After the upgrade, make the ingress frontends from the kept values. `createIngressFrontend` adds one to an existing ingress, and `createDeploymentIngress` makes the ingress of a port that has none with its ingress frontends. Make none for a deployment whose address a user removed.

For `0140`, this query lists the ingress access tokens that have a listed id, or the hash of the listed token on an ingress of its deployment. It prints no hash.

```sql
SELECT t.id AS listed_id, a.id AS ingress_access_token_id, a.ingress_id
FROM public.deployment_access_tokens AS t
JOIN public.ingress_access_tokens AS a
    ON a.id = t.id OR (a.token_hash = t.token_hash AND a.ingress_id IN (
        SELECT b.ingress_id FROM public.ingress_backends AS b
        WHERE b.entity_type = 'deployment' AND b.entity_id = t.deployment_id))
WHERE t.id IN ('<token id>');
```

For `0143`, this query lists the rows it counts. It prints no hash.

```sql
SELECT t.id, t.deployment_id, t.created_at, t.expires_at
FROM public.deployment_access_tokens AS t
WHERE t.created_at > (
        SELECT v.tstamp AT TIME ZONE 'UTC' - interval '14 hours' FROM public.goose_db_version AS v
        WHERE v.version_id = 140 AND v.is_applied ORDER BY v.id DESC LIMIT 1)
    AND NOT EXISTS (SELECT 1 FROM public.ingress_access_tokens AS a WHERE a.id = t.id)
    AND (t.expires_at IS NULL OR t.expires_at > now())
    AND EXISTS (
        SELECT 1 FROM public.ingress_backends AS b
        JOIN public.ingress_frontends AS f ON f.ingress_id = b.ingress_id
        WHERE b.entity_type = 'deployment' AND b.entity_id = t.deployment_id AND f.state <> 'releasing');
```

The time `0140` applied is read with a margin of up to 26 hours. Tell the rows apart by `created_at`:

1. Read the time `0140` applied. It has no zone: it is in the time zone of the session that applied `0140`, so run `SET TimeZone` to that zone before you compare it with `created_at`.

   ```sql
   SELECT v.tstamp FROM public.goose_db_version AS v
   WHERE v.version_id = 140 AND v.is_applied ORDER BY v.id DESC LIMIT 1;
   ```

2. A row written before that time needs no new token when it is one of these:
   - A token `0140` moved and a user purged afterwards.
   - The token of a dependency of a deployment group, removed with the delete of the component or the group.
3. A row written before that time can also be a token `0140` did not move because its deployment had no ingress frontend, which has one now. If it is still needed, note its `deployment_id` and `expires_at`.
4. For a row written after that time, an old manager wrote it. Note its `deployment_id` and `expires_at`.
5. Delete the listed rows with `DELETE FROM public.deployment_access_tokens WHERE id IN (...)` and run `manager migrate up` again.
6. After the run, on the new manager, create a token with `createIngressAccessToken` for each noted deployment, on the ingress its `url` belongs to.
   An expiry is at most the `maxAccessTokenLifetimeDays` of `globalSettings` days ahead (365 by default): choose one within that for a noted `expires_at` that is empty or further away. Leaving it out gives the shorter of 90 days and that maximum, and a longer one answers a bad request.

For `0144` and a waiting component with a `RoutePort` its revision does not have, set it to a port of the revision, or to `null`, with the manager and the worker stopped, and run it again. With `null`, a public component takes the first port and another one is not specified.

```sql
SELECT id, spec -> 'Deployment' -> 'RoutePort', spec -> 'Revision' -> 'Ports'
FROM public.deployment_group_components WHERE id IN ('<component id>');
UPDATE public.deployment_group_components
SET spec = jsonb_set(spec, '{Deployment,RoutePort}', '<port or null>') WHERE id = '<component id>';
```

For `0144` and a waiting component with no default group, do one of these with the manager and the worker stopped, and run it again. The error names up to 20, so it may stop again.

- Make a group of the purpose the default. `0113` makes `default-public` and `default-authenticated`. A purpose has at most one default.

  ```sql
  SELECT name, purpose, is_default FROM public.ingress_gateway_groups ORDER BY purpose, name;
  UPDATE public.ingress_gateway_groups SET is_default = true, updated_at = now() WHERE name = '<group name>';
  ```

  The component takes that group. The worker rejects the component while its domain or its project does not allow the group, so connect the group to them after the upgrade when they do not.

- Or, for a component listed as `public` and only when there is a default `authenticated` group, remove its setting. It is then not specified: one frontend in the default authenticated group on the first port when it is HTTP. With no such group the worker rejects the component.

  ```sql
  UPDATE public.deployment_group_components
  SET spec = jsonb_set(jsonb_set(spec, '{Deployment,OpenToPublic}', 'false'), '{Deployment,RoutePort}', 'null')
  WHERE id IN ('<component id>');
  ```

For `0079`, do one of these and run it again:

- Run `manager seed apply` when the preset `domain_admin` is missing.
- Restore the deleted role (`state = 'ready'`, `deleted_at = NULL`).
- Add the missing `virtual_entities` row of type `domain`.
- Set `users.role` to `user` for the listed users. They lose the rights of the domain admin.

## Resource group assignments (`0154`)

A session of `v2` needs its resource group assigned to the project and to the domain of the project. `main` took an assignment to the domain, to the project or to a keypair of the user. `0154` assigns:

1. a resource group of a domain to every project of the domain, then
2. a resource group of a project to the domain of the project.

It leaves out a deleted project and one whose purge is requested, and keeps the assignments that exist. Step 1 uses the assignments of a domain that existed before the run, so a resource group of one project does not open to the other projects of its domain.

- A domain that takes a resource group in step 2 reads it, and so does whoever reads the resource groups of the domain. The default role `domain_member` has `resource_group: [read]`, so with the default settings every member of the domain sees the name of a resource group that was assigned to one project.
- A project made after the upgrade has no resource group: an administrator assigns them. A restored project keeps only the assignments it had and does not get those of `0154`. The run reports the number of deleted and purge requested projects left out in a `NOTICE`.
- An assignment to a keypair became one to its user, which no session of `v2` takes. To list what a user loses, run on the database of `v2` after the upgrade the query below. It lists each project of a user where the user had the resource group from a keypair and cannot use it now. Assign the resource group to the project and its domain where it is still needed, which opens it to every member of the project. The query does not list an inactive resource group or a user or project that is not `ready`: run it again after you activate or restore one.

```sql
SELECT u.id AS user_id, u.email, g.id AS resource_group_id, g.name AS resource_group, p.id AS project_id, p.name AS project
FROM user_resource_group_relations r
JOIN users u ON u.id = r.user_id AND u.state = 'ready'
JOIN resource_groups g ON g.id = r.resource_group_id AND g.is_active
JOIN virtual_entities un ON un.entity_type = 'user' AND un.entity_id = u.id
JOIN entity_memberships em ON em.member_entity_id = un.id
JOIN virtual_entities pn ON pn.id = em.virtual_entity_id AND pn.entity_type = 'project'
JOIN projects p ON p.id = pn.entity_id AND p.state = 'ready'
WHERE NOT EXISTS (SELECT 1 FROM project_resource_group_relations pr WHERE pr.project_id = p.id AND pr.resource_group_id = g.id)
    OR NOT EXISTS (SELECT 1 FROM domain_resource_group_relations dr WHERE dr.domain_id = p.domain_id AND dr.resource_group_id = g.id)
ORDER BY u.email, g.name, p.name;
```

## Permissions `0139` widens

`0139` gives some roles more than they could do before:

- A project admin and a domain admin open the session apps of other users in their scope.
- A role made by hand with the UPDATE of `session` or of `deployment` only opens the apps of the other type too.
- The default admin and user presets (`domain_admin`, `project_admin`, `user_owner`) and their roles get every operation on `ingress`, also after an UPDATE was removed from them.

To list them before the run, on the database of `main` or of `v2`:

```sql
WITH subjects AS (
    SELECT 'role preset' AS kind, id, name, id AS preset_id FROM role_presets
    UNION ALL
    SELECT 'role', id, name, role_preset_id FROM roles
),
updates AS (
    SELECT role_preset_id AS id, entity_type FROM role_permission_presets WHERE permission & 2 <> 0
    UNION
    SELECT role_id, entity_type FROM permissions WHERE permission & 2 <> 0 AND all_fields
),
held AS (
    SELECT s.kind, s.id, s.name,
        EXISTS (SELECT 1 FROM role_presets d WHERE d.id = s.preset_id AND d.scope_id IS NULL
            AND (d.name, d.scope_type) IN (('domain_admin', 'domain'), ('project_admin', 'project'))) AS admin,
        EXISTS (SELECT 1 FROM role_presets d WHERE d.id = s.preset_id AND d.scope_id IS NULL
            AND d.name = 'user_owner' AND d.scope_type = 'user') AS owner,
        EXISTS (SELECT 1 FROM updates u WHERE u.id = s.id AND u.entity_type = 'session') AS has_session,
        EXISTS (SELECT 1 FROM updates u WHERE u.id = s.id AND u.entity_type IN ('deployment', 'model_deployment')) AS has_deployment
    FROM subjects s
)
SELECT h.kind, h.id, h.name, w.reason
FROM held h
CROSS JOIN LATERAL (VALUES
    (h.admin, 'admin, opens the session apps of others'),
    (NOT h.admin AND NOT h.owner AND h.has_session <> h.has_deployment, 'UPDATE of one type, opens the apps of the other'),
    ((h.admin OR h.owner) AND NOT (h.has_session AND h.has_deployment), 'default preset without an UPDATE, gets every operation')
) AS w(applies, reason)
WHERE w.applies
ORDER BY w.reason, h.kind, h.name, h.id;
```

On a database of `main` some domain admins have no role yet: `0079` makes it from the preset `domain_admin`.

`0139` gives no `ingress` permission or share for the following. Give one after the upgrade where the apps are still needed:

- A role made by hand whose UPDATE of `session` and `deployment` is of some fields only.
- A pending share past its expiry.

To list them before the run, on the database of `main` or of `v2`:

```sql
SELECT 'role' AS kind, r.id, r.name, 'UPDATE of some fields' AS reason
FROM roles r
WHERE EXISTS (SELECT 1 FROM permissions p WHERE p.role_id = r.id AND p.permission = 2 AND NOT p.all_fields
        AND p.entity_type IN ('session', 'deployment', 'model_deployment'))
    AND NOT EXISTS (SELECT 1 FROM permissions p WHERE p.role_id = r.id AND p.permission = 2 AND p.all_fields
        AND p.entity_type IN ('session', 'deployment', 'model_deployment'))
    AND NOT EXISTS (SELECT 1 FROM role_presets d WHERE d.id = r.role_preset_id AND d.scope_id IS NULL
        AND (d.name, d.scope_type) IN (('domain_admin', 'domain'), ('project_admin', 'project'), ('user_owner', 'user')))
UNION ALL
SELECT 'share', s.id, s.target_entity_type, 'expired offer'
FROM entity_shares s
WHERE s.status = 'pending' AND s.expires_at <= now()
    AND s.target_entity_type IN ('session', 'deployment', 'model_deployment')
    AND (s.permission_cap IS NULL OR s.permission_cap & 2 <> 0)
ORDER BY 1, 3, 2;
```

## Splitting a resource group (`0094`)

List and split the groups before `migrate up`. Each migration commits by itself, so a run that stops at `0094` may have applied earlier ones.
In that case, restore the backup taken before the run, split with the previous version and run the migration again.

List the execution environments of each resource group:

```sql
SELECT g.name AS resource_group, e.name AS execution_environment
FROM resource_groups g JOIN execution_environments e ON e.resource_group_id = g.id
ORDER BY 1, 2;
```

With the previous version still running, keep one environment in each listed group and do this for each other one, in this order:

1. Create a resource group (`adminCreateResourceGroup`) with the settings of the old one.
2. Link it to the domains, projects, users and storage volumes that need the nodes of the environment.
3. Turn off the scheduling of every agent of the environment (`updateAgent`, `schedulable: false`). The agents are named `<environment>_<node>`; do the same for one that appears later.
4. Unlink these agents from the deployments of the old group that name them (`unlinkDeploymentAgent`).
5. Wait until the sessions on these agents end, or end them (`terminateSession`). This includes replica sessions.
   Do this before step 6: depending on its version, the worker moves an agent with an unfinished session or leaves it in the old group.
6. Set the new group on the environment (`updateExecutionEnvironment`, `resourceGroupId`).
7. Wait until the worker moves the agents to the new group, at its next node report.
8. Turn the scheduling of the agents on again (`updateAgent`, `schedulable: true`).

A deployment does not need to end: it keeps its resource group, and its new replicas start on the agents of that group. To run one on the moved nodes, create it in the new group.

Then stop the manager and run the migration.

## Dropping the old columns of an execution environment (`0096`)

The migration names the execution environments whose `resource_group_id` or `node_pool_label` differs from `resource_groups.execution_environment_id`, `execution_environments.node_label_key` and the values of the group.
Restore the backup when earlier migrations were applied, set the resource group and the node pool label of each one again with the previous version (`updateExecutionEnvironment`), and run the migration again.

A resource group change that a manager without `0094` made leaves the cluster on the old group. Setting the new group again is then rejected as a conflict.
For such an environment, set the group in two steps with a previous version that has `0094`, which writes both:

1. Find the group that has the node pool label value of the environment (`fake`: the group that has the cluster). No row means that one step is enough.

   ```sql
   SELECT g.name FROM resource_groups g JOIN execution_environments e ON g.execution_environment_id = e.id
   WHERE e.name = '<execution environment>' AND (e.kind = 'fake' OR EXISTS (
       SELECT 1 FROM resource_group_node_label_values v
       WHERE v.resource_group_id = g.id AND v.execution_environment_id = e.id AND v.value = COALESCE(NULLIF(
           CASE WHEN strpos(e.node_pool_label, '=') > 0 THEN substr(e.node_pool_label, strpos(e.node_pool_label, '=') + 1) END, ''), 'kernel')));
   ```

2. Set that group on the environment (`updateExecutionEnvironment`, `resourceGroupId`).
3. Set the wanted group on the environment. The cluster moves with it.

After the run the cluster of a resource group is set with `executionEnvironmentId` and `nodeLabelValues` of the resource group.
A resource group with an agent cannot take, change or clear its cluster, so set it while the group has no agent.

## Conversions that cannot be undone

| Migration | Change |
|---|---|
| `0018` | An environment variable name that is not valid, a mount of no folder or of a used destination and a persistent network that does not exist are left out (`NOTICE`) |
| `0018` | `kernel_groups.requested_starts_at` and `batch_timeout_sec` are dropped. The session keeps its own |
| `0021` | The document of a session template is dropped. An image, resource group, slot, folder or agent it names that does not exist, and git credentials, are left out (`NOTICE`) |
| `0021` | A mount of a folder that is being purged or failed to be purged, or that the owner cannot reach, of a path that leaves its folder, or at a destination another mount took is left out (`NOTICE`) |
| `0025` | `object_storage` and `vfs_storage` become `artifact_storage` in the graph, the permissions and the presets. The audit log keeps the old names |
| `0027` | The graph node of an artifact registry moves from the id of its kind row to the id of the artifact registry |
| `0028` | A `delete-complete` vfolder is deleted with its auto mounts, mount policies, shares and roles (`NOTICE`) |
| `0028` | `max_files`, `max_size`, `num_files`, `cur_size`, `last_used` and `status_history` of a vfolder are dropped, `status_changed` is kept only as `deleted_at`, a `creator_id` of no user is emptied, and the `creator` email of a vfolder left with no `creator_id` is dropped (`NOTICE`) |
| `0028` | A vfolder whose create or clone did not end (`creating`) becomes `failed` (`NOTICE`) |
| `0029` | READ permission rows on registries of the roles and presets of the public scope are deleted |
| `0029` | The webhook secret of a registry of a type other than `harbor2` is dropped, and a `NOTICE` gives the number of them |
| `0034` | `max_concurrent_sessions`, `max_concurrent_sftp_sessions`, `max_containers_per_session` and `max_pending_session_count` of 0 or less become no limit (NULL) |
| `0034` | `max_network_count` below 0 becomes no limit (NULL) |
| `0035` | `max_vfolder_count` and `max_quota_scope_size` of 0 or less become no limit (NULL) |
| `0034` | `max_concurrent_logins`, `max_session_count_per_model_session` and `max_customized_image_count` keep 0 (none allowed), and a negative value becomes 0 |
| `0034`, `0036` | A slot map that is not an object holds no slot, and a slot with a null value is skipped |
| `0034` | A user takes the policy of the first keypair by `is_default DESC, is_active DESC, created_at, access_key` |
| `0035` | The allowed hosts of a keypair policy go to the users that have an active or default keypair with it |
| `0036` | Handler settings the scheduling profile does not hold, `default_failure_policy` and `default_kernel_execution_spec.starts_at` are not moved (`NOTICE`) |
| `0036` | `fair_share_spec.decay_unit_days` is not moved (`NOTICE`). A usage bucket is one day, as `main` writes it whatever the value is |
| `0038` | A preset of a deleted resource group goes with its node, edges, labels, shares and the roles scoped to it |
| `0039` | The decayed usage of a slot that `resource_slot_types` does not have is dropped from a fair share |
| `0039` | A fair share of a resource group, domain, project or user that does not exist is deleted (`NOTICE`). The `resource_weights`, `half_life_days`, `lookback_days` and `decay_unit_days` of a row are dropped |
| `0040` | The domain name of a usage record or bucket is dropped. A deleted domain gets a new id, which a `NOTICE` gives with its name |
| `0041` | The rows of an old policy that became no policy are dropped. A label of one key on one policy keeps the keypair policy value |
| `0042` | `projects.dotfiles`, `association_groups_users` and `users.status_info` are dropped. Auto generated files and the permission graph hold the first two; a membership the graph does not have is lost (`NOTICE`) |
| `0044` | The login sessions of main are deleted |
| `0045`, `0046` | A fragment with no owner scope, a label with no entity node and a notification rule with no channel are deleted |
| `0046` | `audit_logs.lookup_kind`, `lookup_key` and `error_logs.is_read` are dropped, and a `triggered_by` that is not a UUID becomes NULL |
| `0047` to `0051` | A row the spec drops goes with its node, the roles scoped to it, its shares and its labels (`NOTICE`) |
| `0049` | A null `count` or `percent` of the rolling settings of a revision preset is cleared |
| `0049` | A revision preset whose image does not exist is deleted with its resource slots and values, and a revision made from it names no preset. This includes a preset that was used on `main` by naming an image in the deployment request (`NOTICE`) |
| `0049` | A preset resource slot of quantity 0 is deleted, a repeated resource option name keeps its last value, a `revision_history_limit` of 0 or less becomes 2147483647, and a `preset_values` entry with no runtime variant preset or repeating one is left out (`NOTICE`) |
| `0050` | A model card whose domain is not the domain of its project takes the one of the project (`NOTICE`) |
| `0051` | An access token of main (JWT) is deleted. `v1_access_token_hashes` keeps its deployment, the SHA-256 hash of the whole token and its `exp` (NULL without one), which `0127` moves. The token itself is not stored |
| `0051` | No hash is kept, and a `NOTICE` gives the number for each reason, of a token that is expired, is not a JWT signed with HS256, is signed with an example `jwt_secret` (`some_jwt_secret`, `JWT_SECRET`), repeats another, or belongs to a deployment `0051` deletes. Issue a new token for it |
| `0051` | A deployment whose creator is not a user keeps no creator (`NOTICE`) |
| `0051` | A destroyed deployment whose owner is not a user is deleted with its revisions, replicas and auto scaling rules (`NOTICE`) |
| `0051` | A finished replica without a replica group is deleted (`NOTICE`) |
| `0051` | An auto scaling rule is moved when it is a `kernel` rule of `cpu_util`, `mem` or `cuda_util` or a `prometheus` rule with a preset. The others are deleted (`NOTICE`) |
| `0051` | A `preset_values` entry of a revision whose preset does not exist is deleted, and of two entries of one preset the later one stays (`NOTICE`) |
| `0051` | A `revision_history_limit` of 0 or less becomes 2147483647, a negative replica count 0 and a `cooldown_seconds` of 0 or less 1 (`NOTICE`) |
| `0051` | The target replica group of a rolling deploy, which is the primary group, is cleared, and so is a null `count` or `percent` of a rolling policy |
| `0051` | `deployment_auto_scaling_policies` is dropped (`NOTICE`). The rules it was made of are moved on their own |
| `0053` | A filter label `agent_id` of an idle checker becomes `backendai_agent_id`, with the id of the agent as its value |
| `0069` | The old `login_failures` rows are deleted. `failed_rejected_by_hook` in `login_history` becomes `failed_rejected_by_policy` |
| `0079` | Every `admin` user becomes `user`. Only a `ready` one gets the `domain_admin` role of its domain |
| `0096` | `execution_environments.resource_group_id` and `node_pool_label` are dropped |
| `0103` | `agent_resources.device_count`, `device_memory` and `device_shareable` are dropped. `agent_devices` holds the devices |
| `0111` | The entity shares of a model deployment move to `model_deployment` |
| `0114` | The `model_deployment` node, edges, shares, labels, fields and audit records move to `deployment` of the same id |
| `0114` | The permissions of `deployment` and `model_deployment` in a role or a role preset are merged as a union, so a role or a preset may become wider (`NOTICE`) |
| `0114` | A `deployment` label whose key the model deployment holds too is dropped (`NOTICE`) |
| `0114` | A model deployment keeps the graph edges of its `model_deployment` node only. An edge only its `deployment` node held is removed, the owning edge of a project or user included, and one both held with another cap takes that of the `model_deployment` node (`NOTICE` with the numbers, and the ids of the deployments left with no owning scope) |
| `0120` | The model columns of `deployment_revisions` and `deployment_revision_runtime_variant_preset_values` are dropped, with the `model_definition` under a `model_definition_override` (`NOTICE` with the number) |
| `0122` | A domain or a project that may use no ingress gateway group may use the default authenticated one (`NOTICE` with the number). One whose administrator removed every group is linked again: remove it once more after the upgrade |
| `0124` | A deployment that is not terminating, with an HTTP or preopen route port or a model with ports to fill, gets an ingress frontend in the default group of its public setting, whether or not its domain and project may use the group. One whose route port is not HTTP gets none (`NOTICE` with both numbers) |
| `0127` | The hash of each JWT of `main` becomes an access token of the ingress frontend the `url` of its deployment is of, and `v1_access_token_hashes` is dropped. One without an expiry gets 365 days from the run. One that has expired or whose deployment has no ingress frontend is left out (`NOTICE` with the numbers): issue a new token for it |
| `0134` | Each ingress backend gets an ingress entity in the project and the user of its target (`NOTICE` with the number) |
| `0135` | The columns `open_to_public`, `route_port`, `route_changed_at` and `url` of `deployments` are dropped. The public setting and the route port of a deployment with no ingress frontend and an address in `url` that no ingress frontend of the deployment has are not kept (`NOTICE` with the numbers) |
| `0136` | Each ingress frontend refers to the ingress of its backend and `ingress_backend_id` is dropped. The ids, addresses, tokens and logins do not change |
| `0138` | An access token belongs to the ingress of its frontend and is valid on every address of that ingress. It stays when a frontend is deleted, the last one included, and goes with the ingress. An access login records the ingress and stays of its frontend. Of the tokens of one ingress with one hash, the one that expires last stays (`NOTICE` with the number of the others). The ids, hashes and expiries of the rows kept do not change |
| `0139` | The default roles, and every role and role preset with UPDATE or CREATE on `session` or `deployment`, get permissions on `ingress` (see "Permissions `0139` widens"), and the live shares of those targets that allow UPDATE get shares of their ingresses. Revoking the share of a target does not revoke those: revoke the share of each ingress. The shares of a target with no ingress are not moved (`NOTICE` with the number). An ingress made later takes no share of its target |
| `0140` | A deployment token becomes an access token of the ingress the `url` of its deployment is of, with its id, hash, expiry and creation time. One without an expiry that no dependency of a deployment group refers to gets 365 days from the run, and so does such an ingress access token. One that has expired or whose deployment has no ingress frontend that is not releasing is not moved, and a dependency that referred to it loses its token: add the component again to get one. `ingress_access_tokens.deployment_group_id` is dropped (`NOTICE` with the numbers). The rows of `deployment_access_tokens` stay until `0143` |
| `0143` | `deployment_access_tokens` is dropped (`NOTICE` with the number of rows). The tokens `0140` did not move, expired ones and those of a deployment with no ingress frontend, are gone |
| `0144` | The public setting and the route port of the stored values of deployment group components become ingress frontends: a target port and the default public or authenticated ingress gateway group, or not specified when the component had neither. One whose port is not HTTP, or one the worker no longer makes that has no default group of its setting, gets an empty list and no address (`NOTICE` with the numbers). The values cannot be turned back |
| `0146` | The public setting of a deployment revision preset becomes a list of one ingress frontend, in the default public or authenticated ingress gateway group on no chosen port; one with no setting is not specified. `open_to_public` is dropped (`NOTICE` with the number). The values cannot be turned back |
| `0151` | The `routePort` of a recipe becomes a list of one ingress frontend on that port in the default authenticated ingress gateway group. Where the ports of a configuration, laid over the common settings, have the port with a protocol other than `HTTP` or `PREOPEN`, it becomes an empty list, so a create makes no address (`NOTICE` with both numbers). A recipe without one has no list. The values cannot be turned back |
| `0153` | The metric preset categories `container` and `vllm-inference` take the ids of the seed files (`NOTICE` with the number), and a client that stored an old id does not find the category. The audit records keep the old id |
| `0154` | A resource group of a domain is assigned to every project of the domain, and one of a project to its domain (`NOTICE` with the numbers). See "Resource group assignments (`0154`)" |

After `0112` the worker fills the ports and the command of each model revision main made. It runs as main ran it:

- The stored `startup_command` is cleared, because main did not run it for a model deployment. A definition with no start command runs the command of the image.
  In an execution environment with `EntrypointImage` set, scan such an image again after the upgrade: a replica made before the scan fails with `no_image_command`.
- A health check with `max_retries` 0 is read as 1.
- main started the service of every model of a definition. A replica runs the command of the first model only, with the ports of every model.
  `BACKEND_MODEL_PATH` stays the path of the last model.
- A definition a new revision cannot hold gets its ports and health check only, with no start command and no preset value, and the worker logs why.
  Such a definition has, for example, a `write_tempfile` action, or preset values of the args target and no start command.
  The deployment needs a new revision after the upgrade.
- A revision whose definition names no port gets no replica. The deployment needs a new revision with a port after the upgrade.
  - A deployment that was rolling out such a revision rolls back after its deploying timeout, counted from the upgrade.
  - When the revision it served before has no port either, or there was none, it ends `ready` with no replica.
- A replica leaves out an environment variable of a revision whose name does not match `[-._a-zA-Z][-._a-zA-Z0-9]*`,
  is `.`, starts with `..`, is longer than 253 characters or is `bootstrap.sh`. Kubernetes does not take it, and main set it
  in a Docker container. The revision keeps it, and the worker logs the names without their values.
