Install Backend.AI App Proxy
============================

The app proxy forwards user traffic to the service ports of sessions.
It has two services. Install at least one of each.

- App proxy coordinator: receives requests from the Manager and decides the routes.
- App proxy worker: forwards the traffic.

Refer to :ref:`prepare_python_and_venv` to setup Python and virtual environment
for the services.

Install the latest version of both services for the current Python version:

.. code-block:: console

   $ mkdir -p "${HOME}/app-proxy"
   $ cd "${HOME}/app-proxy"
   $ # Activate a virtual environment if needed.
   $ pip install -U backend.ai-appproxy-coordinator backend.ai-appproxy-worker

If you want to install a specific version:

.. code-block:: console

   $ pip install -U \
   >   backend.ai-appproxy-coordinator==${BACKEND_PKG_VERSION} \
   >   backend.ai-appproxy-worker==${BACKEND_PKG_VERSION}

Use the same version as the Manager.


Prepare the database
--------------------

The coordinator uses its own PostgreSQL database.
Connect to the PostgreSQL server as a superuser and create it:

.. code-block:: psql

   CREATE ROLE appproxy WITH LOGIN PASSWORD 'develove';
   CREATE DATABASE appproxy OWNER appproxy;

Copy the sample
`halfstack.alembic.ini <https://github.com/lablup/backend.ai/blob/main/configs/app-proxy-coordinator/halfstack.alembic.ini>`_
and save it as ``${HOME}/app-proxy/alembic-appproxy.ini``.
Set the ``sqlalchemy.url`` field to the address and the password of the database:

.. code-block:: ini

   sqlalchemy.url = postgresql+asyncpg://appproxy:develove@bai-m1:8100/appproxy

The tables are created after the coordinator is configured.


Local configuration
-------------------

The coordinator and the worker share three secrets: ``api_secret``,
``jwt_secret`` and ``permit_hash.secret``. Generate a value for each of them, and
write the same values in both configuration files:

.. code-block:: console

   $ openssl rand -hex 32

App proxy coordinator
~~~~~~~~~~~~~~~~~~~~~

Refer to the
`coordinator sample template <https://github.com/lablup/backend.ai/blob/main/configs/app-proxy-coordinator/sample.toml.j2>`_
for a detailed description of each section and item. A configuration example
would be:

.. code-block:: toml

   [db]
   type = "postgresql"
   name = "appproxy"
   user = "appproxy"
   password = "develove"
   pool_size = 8
   max_overflow = 64
   addr = { host = "bai-m1", port = 8100 }

   [redis]
   addr = { host = "bai-m1", port = 8110 }
   password = "develove"

   [proxy_coordinator]
   tls_listen = false
   tls_advertised = false
   pid_file = "./coordinator.pid"
   ipc_base_path = "/tmp/backend.ai/ipc"

   [proxy_coordinator.bind_addr]
   host = "0.0.0.0"
   port = 10200

   # The address that the Manager, the workers and the users connect to.
   [proxy_coordinator.advertised_addr]
   host = "bai-m1"
   port = 10200

   [secrets]
   api_secret = "<api secret>"
   jwt_secret = "<jwt secret>"

   [permit_hash]
   secret = "<permit hash secret>"

   [logging]
   level = "INFO"
   drivers = ["console"]

   [logging.console]
   colored = true
   format = "verbose"

Save the contents to ``${HOME}/.config/backend.ai/app-proxy-coordinator.toml``.

App proxy worker
~~~~~~~~~~~~~~~~

Refer to the
`worker sample template <https://github.com/lablup/backend.ai/blob/main/configs/app-proxy-worker/sample.toml.j2>`_
for a detailed description of each section and item. A configuration example
would be:

.. code-block:: toml

   [redis]
   addr = { host = "bai-m1", port = 8110 }
   password = "develove"

   [proxy_worker]
   coordinator_endpoint = "http://bai-m1:10200"
   # A name that identifies the worker. Give each worker a different one.
   authority = "worker-1"
   tls_listen = false
   tls_advertised = false
   frontend_mode = "port"
   protocol = "http"
   accepted_traffics = ["inference", "interactive"]
   api_bind_addr = { host = "0.0.0.0", port = 10201 }
   api_advertised_addr = { host = "bai-m1", port = 10201 }
   pid_file = "./worker.pid"
   ipc_base_path = "/tmp/backend.ai/ipc"

   # The worker assigns one port of the range to each app that a user opens.
   # advertised_host is the address that the users connect to.
   [proxy_worker.port_proxy]
   bind_host = "0.0.0.0"
   advertised_host = "bai-m1"
   bind_port_range = [10205, 10300]

   [secrets]
   api_secret = "<api secret>"
   jwt_secret = "<jwt secret>"

   [permit_hash]
   secret = "<permit hash secret>"

   [logging]
   level = "INFO"
   drivers = ["console"]

   [logging.console]
   colored = true
   format = "verbose"

Save the contents to ``${HOME}/.config/backend.ai/app-proxy-worker.toml``.

Open the port of the coordinator, the API port of the worker and the ports of
``bind_port_range`` to the users.


Create the tables
-----------------

.. code-block:: console

   $ cd "${HOME}/app-proxy"
   $ backend.ai app-proxy-coordinator schema oneshot -f alembic-appproxy.ini


Run Backend.AI App Proxy services
---------------------------------

Start the coordinator first, because the worker registers itself with the
coordinator:

.. code-block:: console

   $ cd "${HOME}/app-proxy"
   $ backend.ai app-proxy-coordinator start-server

Then start the worker in another terminal:

.. code-block:: console

   $ cd "${HOME}/app-proxy"
   $ backend.ai app-proxy-worker start-server

Press ``Ctrl+C`` to stop each service.


Connect a resource group to the coordinator
-------------------------------------------

The Manager reads the address and the API token of the coordinator from the
resource group of a session. Set them for each resource group that uses the
app proxy. The API token is the ``api_secret`` of the coordinator.

Run the following for the ``default`` resource group:

.. code-block:: console

   $ docker compose -f "$HOME/halfstack/postgres-cluster-default/docker-compose.yaml" exec -it backendai-half-db psql -U postgres -d backend \
         -c "UPDATE scaling_groups SET wsproxy_addr = 'http://bai-m1:10200', wsproxy_api_token = '<api secret>' WHERE name = 'default';"


Register systemd service
------------------------

The services can be registered as systemd daemons. It is recommended to
automatically run the services after rebooting the host machine, although this is
entirely optional.

First, create a runner script at ``${HOME}/bin/run-app-proxy.sh``.
It takes the name of the service as the argument:

.. code-block:: bash

   #! /bin/bash
   set -e

   if [ -z "$HOME" ]; then
      export HOME="/home/bai"
   fi

   # -- If you have installed using static python or uv --
   source .venv/bin/activate

   exec backend.ai "$1" start-server

Make the script executable:

.. code-block:: console

   $ chmod +x "${HOME}/bin/run-app-proxy.sh"

Then, create a systemd service file at
``/etc/systemd/system/backendai-app-proxy-coordinator.service``:

.. code-block:: dosini

   [Unit]
   Description=Backend.AI App Proxy Coordinator
   Requires=network.target
   After=network.target remote-fs.target

   [Service]
   Type=simple
   ExecStart=/home/bai/bin/run-app-proxy.sh app-proxy-coordinator
   WorkingDirectory=/home/bai/app-proxy
   User=1100
   Group=1100
   TimeoutStopSec=5
   KillMode=process
   KillSignal=SIGTERM
   PrivateTmp=false
   Restart=always
   RestartSec=10
   LimitNOFILE=5242880
   LimitNPROC=131072

   [Install]
   WantedBy=multi-user.target

Create ``/etc/systemd/system/backendai-app-proxy-worker.service`` with the same
contents, except for the following lines:

.. code-block:: dosini

   Description=Backend.AI App Proxy Worker
   After=network.target remote-fs.target backendai-app-proxy-coordinator.service
   ExecStart=/home/bai/bin/run-app-proxy.sh app-proxy-worker

Finally, enable and start the services:

.. code-block:: console

   $ sudo systemctl daemon-reload
   $ sudo systemctl enable --now backendai-app-proxy-coordinator
   $ sudo systemctl enable --now backendai-app-proxy-worker

   $ # To check the service status
   $ sudo systemctl status backendai-app-proxy-coordinator
   $ # To restart the service
   $ sudo systemctl restart backendai-app-proxy-coordinator
   $ # To stop the service
   $ sudo systemctl stop backendai-app-proxy-coordinator
   $ # To check the service log and follow
   $ sudo journalctl --output cat -u backendai-app-proxy-coordinator -f
