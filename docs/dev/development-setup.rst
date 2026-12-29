.. role:: raw-html-m2r(raw)
   :format: html


Development Setup
=================

Currently Backend.AI is developed and tested under only \*NIX-compatible platforms (Linux or macOS).

The development setup uses a mono-repository for the backend stack and a side-by-side repository checkout of the frontend stack.
In contrast, the production setup uses per-service independent virtual environments and relies on a separately provisioned app proxy pool.

``scripts/install-dev.sh`` installs the following services.
At the end it prints the commands with the options for your setup.

.. list-table::
   :header-rows: 1
   :widths: 25 35 40

   * - Service
     - Source
     - Command
   * - Manager
     - ``src/ai/backend/manager``
     - ``./backend.ai mgr start-server``
   * - Agent
     - ``src/ai/backend/agent``
     - ``./backend.ai ag start-server``
   * - Storage proxy
     - ``src/ai/backend/storage``
     - ``./py -m ai.backend.storage.server``
   * - Webserver
     - ``src/ai/backend/web``
     - ``./py -m ai.backend.web.server``
   * - App proxy coordinator
     - ``src/ai/backend/appproxy/coordinator``
     - ``./backend.ai app-proxy-coordinator start-server``
   * - App proxy worker
     - ``src/ai/backend/appproxy/worker``
     - ``./backend.ai app-proxy-worker start-server``
   * - Halfstack (PostgreSQL, Valkey, etcd)
     - ``docker-compose.halfstack.current.yml``
     - ``docker compose -f docker-compose.halfstack.current.yml up -d``

There are three ways to run the Web UI with these services.

.. list-table::
   :header-rows: 1
   :widths: 25 75

   * - Web UI
     - How to run
   * - Pre-built
     - The webserver serves the files in ``src/ai/backend/web/static``.  Nothing else is needed.
   * - From source
     - Run ``scripts/install-dev.sh`` with ``--editable-webui``, which clones the Web UI into
       ``src/ai/backend/webui``.  There, run ``pnpm run dev`` and ``pnpm run wsproxy``.
   * - Desktop app
     - In the same clone, run ``make dep`` and then ``pnpm run electron:d``.


Installation from Source
------------------------

For the ease of onboarding developer experience, we provide an automated
script that installs all server-side components in editable states with just
one command.

Prerequisites
~~~~~~~~~~~~~

Install the following according to your host operating system.

* `Git LFS <https://git-lfs.github.com/>`_

* `uv <https://docs.astral.sh/uv/>`_

  - ``scripts/install-dev.sh`` installs uv if it is missing, and installs the Python version specified in ``pants.toml`` with ``uv python install``.

* `Docker <https://docs.docker.com/install/>`_

* `Docker Compose <https://docs.docker.com/compose/install/>`_ (v2 required)

* `Pants <https://www.pantsbuild.org/2.32/docs/getting-started/installing-pants>`_

.. warning::

   To avoid conflicts with your system Python such as macOS/XCode versions,
   ``scripts/install-dev.sh`` sets ``[python-bootstrap].search_path`` in ``.pants.rc``
   to the directory of the uv-managed Python.

.. note::

   In some cases, locale conflicts between the terminal client and the remote host
   may cause encoding errors when installing Backend.AI components due to Unicode characters
   in README files.  Please keep correct locale configurations to prevent such errors.

Running the install-dev script
~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~

.. code-block:: console

   $ git clone https://github.com/lablup/backend.ai bai-dev
   $ cd bai-dev
   $ ./scripts/install-dev.sh

.. note::

   The script requires ``sudo`` to check and install several system packages
   such as ``build-essential``.

.. note::

   ``git clone`` leaves the Git LFS files as pointer files because ``.lfsconfig`` excludes them from the download.
   The script downloads them with ``git lfs pull --exclude=""``.

This script will bootstrap `Pants <https://pantsbuild.org>`_ and creates the halfstack
containers using ``docker compose`` with fixture population.
At the end of execution, the script will show several command examples about
launching the service daemons such as manager and agent.
You may execute this script multiple times when you encounter prerequisite errors and
resolve them.
Also check out additional options using ``-h`` / ``--help`` option, such as installing
the CUDA mockup plugin together, etc.

.. versionchanged:: 22.09

   We have migrated to per-package repositories to a semi-mono repository that contains
   all Python-based components except plugins.  This has changed the installation
   instruction completely with introduction of Pants.

.. note::

   To install multiple instances/versions of development environments using this script,
   just clone the repository in another location and run ``scripts/install-dev.sh``
   inside that directory.

   It is important to name these working-copy directories *differently* not to confuse
   ``docker compose`` so that it can distinguish the containers for each setup.

   Unless you customize all port numbers by the options of ``scripts/install-dev.sh``,
   you should ``docker compose -f docker-compose.halfstack.current.yml down`` and ``docker compose -f docker-compose.halfstack.current.yml up -d`` when switching
   between multiple working copies.

.. note::

   By default, the script pulls only the docker image for our standard Python kernel.
   To try out other images, you have to pull them manually afterwards.

.. note::

   Currently there are many limitations on running deep learning images on ARM64 platforms,
   because users need to rebuild the whole computation library stack, although more supported
   images will come in the future.

.. note::

   To install the webui in an editable state, try ``--editable-webui`` flag option when running ``scripts/install-dev.sh``.

.. tip::

   **Using the agent's cgroup-based statistics without the root privilege (Linux-only)**

   To allow Backend.AI to collect sysfs/cgroup resource usage statistics, the Python executable must have the following Linux capabilities: ``CAP_SYS_ADMIN``, ``CAP_SYS_PTRACE``, and ``CAP_DAC_OVERRIDE``.

   .. code-block:: console

      $ sudo setcap \
      >   cap_sys_ptrace,cap_sys_admin,cap_dac_override+eip \
      >   $(readlink -f dist/export/python/virtualenvs/python-default/*/bin/python)


Verifying Installation
~~~~~~~~~~~~~~~~~~~~~~

Refer the instructions displayed after running ``scripts/install-dev.sh``.
We recommend to use `tmux <https://github.com/tmux/tmux/wiki>`_ to open
multiple terminals in a single SSH session.
Your terminal app may provide a tab interface, but when using remote servers,
tmux is more convenient because you don't have to setup a new SSH connection
whenever adding a new terminal.

Ensure the halfstack containers are running:

.. code-block:: console

   $ docker compose -f docker-compose.halfstack.current.yml up -d

Open a terminal for manager and run:

.. code-block:: console

   $ ./backend.ai mgr start-server --debug

Open another terminal for agent and run:

.. code-block:: console

   $ ./backend.ai ag start-server --debug

Open yet another terminal for client and run:

.. code-block:: console

   $ source ./env-local-admin-api.sh  # Use the generated local endpoint and credential config.
   $ # source ./env-local-user-api.sh  # You may choose an alternative credential config.
   $ ./backend.ai config
   $ ./backend.ai run python --rm -c 'print("hello world")'
   ∙ Session token prefix: fb05c73953
   ✔ [0] Session fb05c73953 is ready.
   hello world
   ✔ [0] Execution finished. (exit code = 0)
   ✔ [0] Cleaned up the session.
   $ ./backend.ai ps


Resetting the environment
~~~~~~~~~~~~~~~~~~~~~~~~~

Shutdown all docker containers using ``docker compose -f docker-compose.halfstack.current.yml down`` and delete the entire working copy directory.  That's all.

You may need ``sudo`` to remove the directories mounted as halfstack container volumes
because Docker auto-creates them with the root privilege.


Daily Workflows
~~~~~~~~~~~~~~~

Check out :doc:`/dev/daily-workflows` for your reference.
