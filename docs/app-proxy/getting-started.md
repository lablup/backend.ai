# Getting started

`scripts/install-dev.sh` sets up the app proxy together with the other components. It creates:

- The `appproxy` database and its tables
- `app-proxy-coordinator.toml`, `app-proxy-worker.toml` and `alembic-appproxy.ini` in the repository root
- The address and the API token of the coordinator in every resource group

Start the coordinator first, then the worker:

```sh
./backend.ai app-proxy-coordinator start-server --debug
./backend.ai app-proxy-worker start-server --debug
```

For the other development tasks, see [Daily Development Workflows](https://docs.backend.ai/en/latest/dev/daily-workflows.html).

## Setting up the app proxy by hand

Follow these steps to add the app proxy to a development setup that does not have it.
The ports are the defaults of `scripts/install-dev.sh`.

### Database

1. Open the database shell with `./backend.ai mgr dbshell` and create the account and the database.
   Do not use `#` or `%` in the password, because the password becomes a part of a URL.

   ```sql
   CREATE ROLE appproxy WITH LOGIN PASSWORD '<database password>';
   CREATE DATABASE appproxy;
   GRANT ALL PRIVILEGES ON DATABASE appproxy TO appproxy;
   \c appproxy
   GRANT ALL ON SCHEMA public TO appproxy;
   ```

2. Copy `configs/app-proxy-coordinator/halfstack.alembic.ini` to `alembic-appproxy.ini` and set the database address:

   ```ini
   sqlalchemy.url = postgresql+asyncpg://appproxy:<database password>@localhost:8101/appproxy
   ```

3. Create the tables:

   ```sh
   ./py -m alembic -c alembic-appproxy.ini upgrade head
   ```

### Configuration files

1. Copy the sample files:

   ```sh
   cp configs/app-proxy-coordinator/halfstack.toml app-proxy-coordinator.toml
   cp configs/app-proxy-worker/halfstack.toml app-proxy-worker.toml
   ```

2. Set `[db]` in `app-proxy-coordinator.toml` to the database above, and `[redis]` in both files to the Valkey of
   the halfstack.
3. Generate a value for each of `[secrets].api_secret`, `[secrets].jwt_secret` and `[permit_hash].secret`. Write
   the same values in both files.
4. Set the address and the API token of the coordinator in the resource groups, in `./backend.ai mgr dbshell`:

   ```sql
   UPDATE scaling_groups SET wsproxy_api_token = '<api_secret>', wsproxy_addr = 'http://localhost:10200';
   ```

## Accessing from another machine

When the app proxy runs on a remote server and the browser on your machine, use the IP address of the server that
your machine can connect to.

| Where | Setting |
|---|---|
| `app-proxy-coordinator.toml` | `[proxy_coordinator.bind_addr].host`, `[proxy_coordinator.advertised_addr].host` |
| `app-proxy-worker.toml` | `[proxy_worker].api_bind_addr.host`, `[proxy_worker].api_advertised_addr.host`, `[proxy_worker.port_proxy].bind_host`, `[proxy_worker.port_proxy].advertised_host` |
| `scaling_groups` table | `UPDATE scaling_groups SET wsproxy_addr = 'http://<server IP>:10200';` |

Restart the coordinator and the worker after the change.
