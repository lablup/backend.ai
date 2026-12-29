Daily Development Workflows
===========================

About Pants
-----------

We use `Pants <https://pantsbuild.org>`_ to build packages, manage the lockfiles,
export the virtualenvs, check ``BUILD`` files and run tests in the mono-repository
of Python components.  ruff, flake8 and import-linter run outside Pants.  ty runs
outside Pants with ``./ty``, or through Pants with ``pants check``, which is slower.

Pants is a graph-based async-parallel task executor written in Rust and Python.
It is tailored to building programs with explicit and auto-inferred
dependency checks and aggressive caching.

Key concepts
~~~~~~~~~~~~

* The command pattern:

  .. code-block:: console

      $ pants [GLOBAL_OPTS] GOAL [GOAL_OPTS] [TARGET ...]

* Goal: an action to execute

  - You may think this as the root node of the task graph executed by Pants.

* Target: objectives for the action, usually expressed as ``path/to/dir:name``

  - The targets are declared/defined by ``path/to/dir/BUILD`` files.

* The global configuration is at ``pants.toml``.

* Recommended reading: https://www.pantsbuild.org/2.32/docs/using-pants/key-concepts/targets-and-build-files

Inspecting build configurations
~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~

* Display all targets

  .. code-block:: console

      $ pants list ::

  - This list includes the full enumeration of individual targets auto-generated
    by collective targets (e.g., ``python_sources()`` generates multiple
    ``python_source()`` targets by globbing the ``sources`` pattern)

* Display all dependencies of a specific target (i.e., all targets required to
  build this target)

  .. code-block:: console

      $ pants dependencies --transitive src/ai/backend/common:src

* Display all dependents of a specific target (i.e., all targets affected when
  this target is changed)

  .. code-block:: console

      $ pants dependents --transitive src/ai/backend/common:src

.. note::

   Pants statically analyzes the source files to enumerate all its imports
   and determine the dependencies automatically.  In most cases this works well,
   but sometimes you may need to manually declare explicit dependencies in
   ``BUILD`` files.

Running lint and type check
---------------------------

The linters run outside Pants:

.. code-block:: console

    $ ./ruff check
    $ ./ruff format --check
    $ dist/devtools-venv/bin/flake8   # the repository rules
    $ ./lint-imports                  # the import contracts between layers

``./ruff`` and ``./lint-imports`` install the ``lint`` group of ``pyproject.toml``
into ``dist/devtools-venv``, which also contains flake8.

To check only a part of the tree, pass the paths:

.. code-block:: console

    $ ./ruff check src/ai/backend/common tests/unit/common

``pants lint`` runs only the visibility rules of the ``BUILD`` files:

.. code-block:: console

    $ pants lint ::

Type checking runs `ty <https://docs.astral.sh/ty/>`_ outside Pants.
Run it with ``./ty`` over the whole tree or over the paths you work on.
``./ty`` installs the version the ``typecheck`` group of ``pyproject.toml`` pins into ``dist/devtools-venv`` when it is missing or another version.
It reads ``[tool.ty]`` of ``pyproject.toml`` and resolves third-party packages from the exported ``python-default`` virtualenv.
CI runs ``ty check`` over the whole tree.
``pants check`` also runs ty, through the ``ty_check`` plugin of ``tools/pants-plugins``.
It is slower than running ty directly, because Pants builds a virtualenv of the third-party packages for it first.

.. code-block:: console

    $ ./ty check
    $ ./ty check src/ai/backend/manager
    $ pants check src/ai/backend/manager::

Running formatters
------------------

If you encounter failure from ``ruff``, you may run the following to automatically fix the lint issues
and the code style issues.

.. code-block:: console

   $ ./ruff check --fix
   $ ./ruff format

Running unit tests
------------------

Here are various methods to run tests:

.. code-block:: console

    $ pants test ::
    $ pants test tests/unit/manager/test_registry.py
    $ pants test tests/unit/manager/test_registry.py -- -k test_drops_zero_quantity_slots
    $ pants test tests/unit/common::          # Run common/**/test_*.py
    $ pants test tests/unit/common:tests      # Run common/test_*.py
    $ pants test tests/unit/common/clients::  # Run common/clients/**/test_*.py

To run only the tests of the changed files, use ``--changed-since``:

.. code-block:: console

    $ pants test --changed-since=HEAD~1

To specify extra environment variables for tests, use the ``--test-extra-env-vars``
option:

.. code-block:: console

    $ pants test \
    >   --test-extra-env-vars=MYVARIABLE=MYVALUE \
    >   tests/unit/common:tests

Running integration tests
-------------------------

.. code-block:: console

    $ ./backend.ai test run-cli user,admin

Building wheel packages
-----------------------

To build a specific package:

.. code-block:: console

    $ pants \
    >   --tag="wheel" \
    >   package \
    >   src/ai/backend/common:dist
    $ ls -l dist/*.whl

If the package content varies by the target platform, use:

.. code-block:: console

    $ pants \
    >   --tag="wheel" \
    >   --tag="+platform-specific" \
    >   --platform-specific-resources-target=linux_arm64 \
    >   package \
    >   src/ai/backend/runner:dist
    $ ls -l dist/*.whl

Building scie executables
-------------------------

Each component exposes ``…:<name>`` (lazy) and ``…:<name>-fat`` (eager)
``pex_binary`` targets that PEX bundles into a `scie
<https://github.com/a-scie/jump>`_ self-contained executable. For example:

.. code-block:: console

    $ pants package src/ai/backend/client:backendai-client-fat
    $ ls -l dist/backendai-client-fat

During the build, PEX delegates to the ``science`` binary, which downloads
``scie-jump``, ``ptex``, and the embedded Python interpreter from GitHub.
Anonymous GitHub requests are rate-limited per IP; when the limit is hit, the
``science-fat-<platform>.sha256`` or ``scie-jump-…sha256`` URL returns an HTML
error page and the build fails with a checksum mismatch where the expected
digest looks like ``<!DOCTYPE…`` instead of a hex string.

To avoid this on local machines, export a GitHub Personal Access Token (a
read-only token works — only public release assets are fetched) and let Pants
forward it to its subprocesses. ``pants.toml`` already declares
``SCIENCE_AUTH_GITHUB_COM_BEARER`` and ``SCIENCE_AUTH_API_GITHUB_COM_BEARER``
under ``[subprocess-environment]``, so all you need is to provide the values.
The easiest place is the (gitignored) ``.pants.env`` file at the repo root:

.. code-block:: bash

    # .pants.env
    SCIENCE_AUTH_GITHUB_COM_BEARER=ghp_xxx...      # for scie-jump / ptex / science downloads
    SCIENCE_AUTH_API_GITHUB_COM_BEARER=ghp_xxx...  # for python-build-standalone release listing

Alternatively, export the same variables in your shell profile. Either way the
``science`` subprocess will authenticate to ``github.com`` and
``api.github.com`` and the digest URLs will return the real ``.sha256`` body.

Using IDEs and editors
----------------------

Pants has an ``export`` goal to auto-generate a virtualenv that contains all
external dependencies installed in a single place.
This is very useful when you use IDEs and editors.

To (re-)generate the virtualenv(s), run:

.. code-block:: console

    $ pants export --resolve=RESOLVE_NAME  # you may add multiple --resolve options

You may display the available resolve names by (the command works with Python 3.12 or later):

.. code-block:: console

    $ python -c 'import tomllib,pathlib;print("\n".join(tomllib.loads(pathlib.Path("pants.toml").read_text())["python"]["resolves"].keys()))'

Similarly, you can export all virtualenvs at once:

.. code-block:: console

    $ python -c 'import tomllib,pathlib;print("\n".join(tomllib.loads(pathlib.Path("pants.toml").read_text())["python"]["resolves"].keys()))' | sed 's/^/--resolve=/' | xargs pants export

Then configure your IDEs/editors to use
``dist/export/python/virtualenvs/python-default/PYTHON_VERSION/bin/python`` as the
interpreter for your code, where ``PYTHON_VERSION`` is the interpreter version
specified in ``pants.toml``.

As of Pants 2.16, you must export the virtualenvs by the individual lockfiles
using the ``--resolve`` option, as all tools are unified to use the same custom resolve subsystem of Pants and the ``::`` target no longer works properly, like:

.. code-block:: console

    $ pants export --resolve=python-default

To make LSP (language server protocol) services like PyLance to detect our source packages correctly,
you should also configure ``PYTHONPATH`` to include the repository root's ``src`` directory and
``plugins/*/`` directories if you have added Backend.AI plugin checkouts.

For linters and formatters, configure the tool executable paths to indicate
``dist/export/python/virtualenvs/RESOLVE_NAME/PYTHON_VERSION/bin/EXECUTABLE``.

Ruff runs outside Pants. Run it with ``./ruff``, which installs the ``lint`` group of ``pyproject.toml``
into ``dist/devtools-venv`` when ruff is missing or another version,
and point the editor at ``dist/devtools-venv/bin/ruff``.

Currently we have the following Python tools to configure in this way:

* ``ruff``: Provides a fast linting (combining pylint, flake8, and isort)
  fixing (auto-fix for some linting rules and isort) and formatting (black)

* ``ty``: Validates the type annotations and performs a static analysis

  .. tip::

     For a long list of arguments or list/tuple items, you could explicitly add a
     trailing comma to force Ruff/Black to insert line-breaks after every item even when
     the line length does not exceed the limit (100 characters).

  .. tip::

     You may disable auto-formatting on a specific region of code using ``# fmt: off``
     and ``# fmt: on`` comments, though this is strongly discouraged except when
     manual formatting gives better readability, such as numpy matrix declarations.

* ``pytest``: The unit test runner framework.

* ``coverage-py``: Generates reports about which source lines were visited during execution of a pytest session.

* ``towncrier``: Generates the changelog from news fragments in the ``changes`` directory when making a new release.

VSCode
~~~~~~

Install the following extensions:

   * Python (``ms-python.python``)
   * Pylance (``ms-python.vscode-pylance``) (optional but recommended)
   * ty (``astral-sh.ty``)
   * Ruff (``charliermarsh.ruff``)
   * For other standard Python extensions like Flake8, isort, and Black,
     *disable* them for the Backend.AI workspace only to prevent interference
     with Ruff's own linting, fixing and formatting.

Set the workspace settings for the Python extension for automatic linting and formatting:

.. code-block:: json

   "[python]": {
      "editor.formatOnSave": true,
      "editor.codeActionsOnSave": {
         "source.fixAll": "explicit",
         "source.organizeImports": "explicit"
      },
      "editor.defaultFormatter": "charliermarsh.ruff"
   }

Note that the main Python interpreter configuration for code navigation and auto-completion
is auto-detected from ``pyproject.toml``.

Set the following keys in the workspace settings to configure Python tools:

.. list-table::
   :header-rows: 1

   * - Setting ID
     - Example value
   * - ``ty.path``
     - ``["/abs/path/to/dist/devtools-venv/bin/ty"]`` (use the absolute path)
   * - ``ruff.path``
     - ``["/abs/path/to/dist/devtools-venv/bin/ruff"]`` (use the absolute path)
   * - ``ruff.nativeServer``
     - ``true``

.. note:: **Changed in July 2023**

   After applying `the VSCode Python Tool migration <https://github.com/microsoft/vscode-python/wiki/Migration-to-Python-Tools-Extensions>`_,
   we no longer recommend to configure ``python.linting.*Path`` and ``python.formatting.*Path`` keys.

Vim/NeoVim
~~~~~~~~~~

There are a large variety of plugins and usually heavy Vimmers should know what to do.

We recommend using `ALE <https://github.com/dense-analysis/ale>`_ or
`CoC <https://github.com/neoclide/coc.nvim>`_ plugins to have automatic lint highlights,
auto-formatting on save, and auto-completion support with code navigation via LSP backends.

.. warning::

   Note that it is recommended to enable only one linter/formatter at a time (either ALE or CoC)
   with proper configurations, to avoid duplicate suggestions and error reports.

When using ALE, it is recommended to have a directory-local vimrc as follows.
First, add ``set exrc`` in your user-level vimrc.
Then put the followings in ``.vimrc`` (or ``.nvimrc`` for NeoVim) in the build root directory:

.. code-block:: vim

   let s:cwd = getcwd()
   let g:ale_python_ruff_executable = s:cwd . '/dist/devtools-venv/bin/ruff'
   let g:ale_linters = { "python": ['ruff'] }
   let g:ale_fixers = {'python': ['ruff']}
   let g:ale_fix_on_save = 1

When using CoC, run ``:CocInstall @yaegassy/coc-ruff`` and register ty as a language server under the ``languageserver`` key.
ty provides the type checking, completion and code navigation with the same ``[tool.ty]`` settings as CI.
We recommend disabling coc-basedpyright in the working copy with ``"basedpyright.enable": false``,
because it reports diagnostics that CI does not report.
Run ``:CocLocalConfig`` after opening a file in the local working copy and put the configurations
in the local configuration file (``.vim/coc-settings.json``):

.. code-block:: json5

   {
     "coc.preferences.formatOnType": true,
     "coc.preferences.formatOnSaveFiletypes": ["python"],
     "basedpyright.enable": false,
     "languageserver": {
       "ty": {
         "command": "/abs/path/to/dist/devtools-venv/bin/ty",  // absolute path
         "args": ["server"],
         "filetypes": ["python"],
         "rootPatterns": ["pyproject.toml"],
       },
     },
     // configuration for @yaegassy/coc-ruff extension
     "ruff.enabled": true,
     "ruff.autoFixOnSave": true,
     "ruff.useDetectRuffCommand": false,
     "ruff.path": "/abs/path/to/dist/devtools-venv/bin/ruff",  // absolute path
     "ruff.nativeServer": true,
   }

Switching between branches
~~~~~~~~~~~~~~~~~~~~~~~~~~

When each branch has different external package requirements, you should run ``pants export``
before running codes after ``git switch``-ing between such branches.

Sometimes, you may experience bogus "glob" warning from pants because it sees a stale cache.
In that case, run ``pgrep pantsd | xargs kill`` and it will be fine.

Downloading the Git LFS files
~~~~~~~~~~~~~~~~~~~~~~~~~~~~~

The prebuilt binaries in ``src/ai/backend/runner`` and ``src/ai/backend/agent/docker`` are Git LFS files.
``.lfsconfig`` excludes them from the download, so ``git clone``, ``git pull`` and ``git switch`` leave a new or changed one as a pointer file.
Download them before running the agent or building packages:

.. code-block:: console

    $ git lfs pull --exclude=""

``git lfs pull`` without ``--exclude=""`` downloads nothing.

Running entrypoints
-------------------

To run a Python program within the unified virtualenv, use the ``./py`` helper
script.  It automatically passes additional arguments transparently to the
Python executable of the unified virtualenv.

``./backend.ai`` is an alias of ``./py -m ai.backend.cli``.

Examples:

.. code-block:: console

    $ ./py -m ai.backend.storage.server
    $ ./backend.ai mgr start-server
    $ ./backend.ai ps

Working with plugins
--------------------

To develop Backend.AI plugins together, the repository offers a special location
``./plugins`` where you can clone plugin repositories and a shortcut script
``scripts/install-plugin.sh`` that does this for you.

.. code-block:: console

    $ scripts/install-plugin.sh <github-owner>/<repo-name>

This is equivalent to:

.. code-block:: console

    $ git clone \
    >   https://github.com/<github-owner>/<repo-name> \
    >   plugins/<repo-name>

Then install the plugin into the exported virtualenv, because the components load
a plugin only when it is installed:

.. code-block:: console

    $ ./py -m pip install -e plugins/<repo-name>

Repeat the installation when ``pants export`` recreates the virtualenv.

Writing test cases
------------------

Mostly it is just same as before: use the standard pytest practices.
Though, there are a few key differences:

- Tests are executed **in parallel** in the unit of test modules.

- Therefore, session-level fixtures may be executed *multiple* times during a
  single run of ``pants test``.

.. warning::

  If you *interrupt* (Ctrl+C, SIGINT) a run of ``pants test``, it will
  immediately kill all pytest processes without fixture cleanup. This may
  accumulate unused Docker containers in your system, so it is a good practice
  to run ``docker ps -a`` periodically and clean up dangling containers.

  To interactively run tests, see :ref:`debugging-tests`.

Here are considerations for writing Pants-friendly tests:

* Ensure that it runs in an isolated/mocked environment and minimize external dependency.

* If required, use the environment variable ``BACKEND_TEST_EXEC_SLOT`` (an integer
  value) to uniquely define TCP port numbers and other resource identifiers to
  allow parallel execution.
  Refer to ``execution_slot_var`` in
  `the Pants docs <https://www.pantsbuild.org/2.32/reference/subsystems/pytest>`_.

* Use ``ai.backend.testutils.bootstrap`` to populate a single-node
  Valkey/etcd/PostgreSQL container as fixtures of your test cases.
  Import the fixture in ``conftest.py`` and use it like a plain pytest fixture.

  - These fixtures create those containers with **OS-assigned public port
    numbers** and give you a tuple of container ID and a
    ``ai.backend.common.types.HostPortPair`` for use in test codes. In manager and
    agent tests, you could just refer ``local_config`` to get a pre-populated
    local configurations with those port numbers.

.. warning::

   **About using /tmp in tests**

   If your Docker service is installed using **Snap** (e.g., Ubuntu 20.04 or
   later), it cannot access the system ``/tmp`` directory because Snap applies a
   private "virtualized" tmp directory to the Docker service.

   You should use other locations under the user's home directory (or
   preferably ``.tmp`` in the working copy directory) to avoid mount failures
   for the developers/users in such platforms.

   It is okay to use the system ``/tmp`` directory if they are not mounted inside
   any containers.

Writing documentation
---------------------

* Build ``dist/docs-venv`` with uv, using the Python version in ``pants.toml``
  and ``docs/requirements.txt``:

  .. code-block:: console

     $ scripts/setup-docs-venv.sh

* You can build the docs as follows:

  .. code-block:: console

     $ source dist/docs-venv/bin/activate
     $ cd docs
     $ make html

* To locally serve the docs:

  .. code-block:: console

     $ cd docs
     $ python -m http.server --directory=_build/html

(TODO: Use Pants' own Sphinx support when `pantsbuild/pants#15512 <https://github.com/pantsbuild/pants/pull/15512>`_ is released.)


Advanced Topics
---------------

Adding new external dependencies
~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~

* Add the package version requirements to the unified requirements file (``./requirements.txt``).

* Update the ``module_mapping`` field in the root build configuration (``./BUILD``)
  if the package name and its import name differs.

* Update the ``type_stubs_module_mapping`` field in the root build configuration
  if the package provides a type stubs package separately.

* Run:

  .. code-block:: console

     $ pants generate-lockfiles
     $ pants export

Merging lockfile conflicts
~~~~~~~~~~~~~~~~~~~~~~~~~~

When you work on a branch that adds a new external dependency and the main branch has also
another external dependency addition, merging the main branch into your branch is likely to
make a merge conflict on ``python.lock`` file.

In this case, you can just do the followings since we can just *regenerate* the lockfile
after merging ``requirements.txt`` and ``BUILD`` files.

.. code-block:: console

   $ git merge main
   ... it says a conflict on python.lock ...
   $ git checkout --theirs python.lock
   $ pants generate-lockfiles --resolve=python-default
   $ git add python.lock
   $ git commit

Resetting Pants
~~~~~~~~~~~~~~~

If Pants behaves strangely, you could simply reset all its runtime-generated files by:

.. code-block:: console

   $ pgrep pantsd | xargs -r kill
   $ rm -r /tmp/*-pants/ .pants.d .pids ~/.cache/pants

After this, re-running any Pants command will automatically reinitialize itself and
all cached data as necessary.

Note that you may find out the concrete path inside ``/tmp`` from ``.pants.rc``'s
``local_execution_root_dir`` option set by ``install-dev.sh``.

.. warning::

   If you have run ``pants`` or the installation script with ``sudo``, some of the above directories
   may be owned by root and running ``pants`` as the user privilege would not work.
   In such cases, remove the directories with ``sudo`` and retry.

Resolving missing directories error when running Pants
~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~

.. code-block:: text

   ValueError: Failed to create temporary directory for immutable inputs: No such file or directory (os error 2) at path "/tmp/bai-dev-PN4fpRLB2u2xL.j6-pants/immutable_inputsvIpaoN"

If you encounter errors like above when running daily Pants commands like ``lint``,
you may manually create the directory one step higher.
For the above example, run:

.. code-block:: shell

   mkdir -p /tmp/bai-dev-PN4fpRLB2u2xL.j6-pants/

If this workaround does not work, backup your current working files and
reinstall by running ``scripts/delete-dev.sh`` and ``scripts/install-dev.sh``
serially.

Changing or updating the Python runtime for Pants
~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~

When you run ``scripts/install-dev.sh``, it installs the Python version in ``pants.toml``
with ``uv python install`` and sets ``[python-bootstrap].search_path`` in ``.pants.rc``
to the directory of that uv-managed Python.

When ``pants.toml`` changes the Python version, or you have removed or upgraded this Python version
with uv, you also need to update ``.pants.rc`` accordingly. The commands are in
`Changing the Python version <https://github.com/lablup/backend.ai/blob/main/BUILDING.md#changing-the-python-version>`_
of ``BUILDING.md``.

.. _debugging-tests:

Debugging test cases (or interactively running test cases)
~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~

When your tests *hang*, you can try adding the ``--debug`` flag to the ``pants test`` command:

.. code-block:: console

   $ pants test --debug ...

so that Pants runs the designated test targets **serially and interactively**.
This means that you can directly observe the console output and Ctrl+C to
gracefully shutdown the tests  with fixture cleanup. You can also apply
additional pytest options such as ``--fulltrace``, ``-s``, etc. by passing them
after target arguments and ``--`` when executing ``pants test`` command.

Installing a subset of mono-repo packages in the editable mode for other projects
~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~

Sometimes, you need to editable-install a subset of packages into other project's directories.
For instance you could mount the client SDK and its internal dependencies for a Docker container for development.

In this case, we recommend to do it as follows:

1. Run the following command to build a wheel from the current mono-repo source:

   .. code-block:: console

      $ pants --tag=wheel package src/ai/backend/client:dist

   This will generate ``dist/backend_ai_client-{VERSION}-py3-none-any.whl``.

2. Run ``pip install -U {MONOREPO_PATH}/dist/{WHEEL_FILE}`` in the target environment.

   This will populate the package metadata and install its external dependencies.
   The target environment may be one of a separate virtualenv or a container being built.
   For container builds, you need to first ``COPY`` the wheel file and install it.

3. Check the internal dependency directories to link by running the following command:

   .. code-block:: console

      $ pants dependencies --transitive src/ai/backend/client:src \
      >   | grep src/ai/backend | grep -v ':version' | cut -d/ -f4 | uniq
      cli
      client
      plugin

4. Link these directories in the target environment.

   For example, if it is a Docker container, you could add
   ``-v {MONOREPO_PATH}/src/ai/backend/{COMPONENT}:/usr/local/lib/python3.13/site-packages/ai/backend/{COMPONENT}``
   to the ``docker create`` or ``docker run`` commands for all the component
   directories found in the previous step.

   If it is a local checkout with a virtualenv, you could replace
   ``{VIRTUALENV_PATH}/lib/python3.13/site-packages/ai/backend/{COMPONENT}`` directories
   with symbolic links to the mono-repo's component source directories.

Boosting the performance of Pants commands
~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~

Since Pants uses temporary directories for aggressive caching, you could make
the ``.tmp`` directory under the working copy root a tmpfs partition:

.. code-block:: console

   $ sudo mount -t tmpfs -o size=4G tmpfs .tmp

* To make this persistent across reboots, add the following line to ``/etc/fstab``:

  .. code-block:: text

     tmpfs /path/to/dir/.tmp tmpfs defaults,size=4G 0 0

* The size should be more than 3GB.
  (Running ``pants test ::`` consumes about 2GB.)

* To change the size at runtime, you could simply remount it with a new size option:

  .. code-block:: console

     $ sudo mount -t tmpfs -o remount,size=8G tmpfs .tmp

Making a new release
~~~~~~~~~~~~~~~~~~~~

Every release is made by ``scripts/release.sh``.
It writes ``VERSION``, consumes the news fragments into the version changelog,
regenerates the sample configs and the API schema dumps, keeps the
maintained-version registry in step, and leaves the result as a
``release: <version>`` commit on a ``release/<version>`` branch.
Do not edit ``VERSION`` or run towncrier by hand.

.. code-block:: console

   $ scripts/release.sh 26.9.0rc1        # cut the 26.9 line off main
   $ scripts/release.sh --lts 26.9.0rc1  # ... as a long-term support line
   $ scripts/release.sh 26.9.0           # final release, on the 26.9 branch
   $ scripts/release.sh 26.9.1           # patch release, on the 26.9 branch

The target version string alone tells the script what kind of release this is,
so nothing has to be classified by hand.

.. list-table::
   :header-rows: 1
   :widths: 25 15 60

   * - Target
     - Run on
     - What it is
   * - ``X.Y.0rc1``
     - ``main``
     - Feature completion for ``X.Y``: this rc cuts the release line.  It is the
       only target that registers ``X.Y`` in
       ``.github/maintained-versions.yml``, and therefore the only one that
       takes ``--lts``.  See `Making a new release branch`_.
   * - later rcs, ``X.Y.0``, ``X.Y.Z``
     - ``X.Y``
     - Released from the version branch.  The fixes in it arrived as backports
       from ``main``.

What the script does, in the order that matters:

* ``VERSION`` is set to the target.  It records **the version that tree released
  last**, so it always matches a tag; it is never a development placeholder.

* ``NEXT_RELEASE_VERSION`` references (``src/ai/backend/common/meta/meta.py``)
  are frozen to the target, then ``ruff check --fix`` and ``ruff format`` clean up.  This is skipped
  for pre-releases (``rc``/``a``/``b``/``dev``/``post``) so the placeholder
  survives until the stable release is cut.

* The news fragments in ``changes/`` are consumed into ``CHANGELOG/X.Y.md`` --
  one changelog file per version branch, so two versions releasing on the same
  day cannot conflict.  towncrier is skipped entirely when there is no fragment
  to consume.  The root ``CHANGELOG.md`` archives the releases made before the
  split and is never written to again.

* ``.github/scripts/update-maintained-versions.sh`` registers the line when the
  target is the ``X.Y.0rc1`` that cuts it, and retires the lines that are due in
  the same pass.  Report its output: a retirement means that version stops
  receiving backports and drops out of the installer channel selection.  See
  :doc:`/dev/version-management-and-upgrades`.

* ``NEXT_RELEASE_VERSION`` is not advanced here.  When an ``X.Y.0rc1`` cuts
  ``X.Y``, it is advanced after the merge, as in `Making a new release branch`_.

Then, by hand:

* Open a pull request from ``release/<version>``.  Keep the ``release:`` title
  prefix -- it is what excludes the PR from the news-fragment check and turns on
  the release path in CI.

* For a final release, consolidate the rc heading blocks of the same version into
  the final one in ``CHANGELOG/X.Y.md`` before merging, so the released version's
  notes are complete on their own.

* After the merge, tag the merge commit with the bare version (``26.9.0``, no
  ``v`` prefix, lightweight) and push the tag.  **Pushing the tag is what
  publishes the release**: it triggers ``ci.yml``'s ``make-final-release``, which
  builds the wheels and SCIEs and uploads them to the GitHub Release and PyPI.
  Later rc tags are published the same way; the ``X.Y.0rc1`` that cuts a line is
  the one exception -- a script tags it, as in `Making a new release branch`_.

* After a final release, bring its ``CHANGELOG/X.Y.md`` back to ``main``.  The
  script opens the pull request, or prints why there is nothing to carry over:

  .. code-block:: console

      $ git switch main && git pull --ff-only
      $ git fetch --tags origin
      $ .github/scripts/sync-changelog-to-main.sh <version> --dry-run
      $ .github/scripts/sync-changelog-to-main.sh <version>

* When making a new major release, snapshot of prior release's final DB migration history
  should be dumped. This will later help to fill out missing gaps of DB revisions when
  upgrading outdated cluster. The output then should be committed to **next** major release.

  .. code-block:: console

      $ ./backend.ai mgr schema dump-history > src/ai/backend/manager/models/alembic/revision_history/<version>.json

  Suppose you are trying to create both fresh baked 24.09.0 and good old 24.03.10 releases.
  In such cases you should first make a release of version 24.03.10, move back to latest branch, and then
  execute code snippet above with `<version>` set as `24.03.10`, and release 24.09.0 including the dump.

  To make workflow above effective, be aware that backporting DB revisions to older major releases will no longer
  be permitted after major release version is switched.

Making a new release branch
~~~~~~~~~~~~~~~~~~~~~~~~~~~

A version branch is named ``YY.S`` -- the year and the sprint number, like
``26.8``.  It is not created ahead of a release: **cutting the line and releasing
its first rc are one action.**

* Run ``scripts/release.sh [--lts] X.Y.0rc1`` on ``main`` and merge the resulting
  pull request, as in `Making a new release`_.  That single PR already contains
  everything the branch needs: ``VERSION``, the frozen
  ``NEXT_RELEASE_VERSION``, the regenerated schema dumps, ``CHANGELOG/X.Y.md``,
  and the registry entry for ``X.Y``.

* After the merge, run the following in a clean checkout, with your own ``gh``
  login and the permission to push tags and version branches to ``origin``
  (``lablup/backend.ai``):

  .. code-block:: console

      $ git fetch --tags origin main
      $ commit=$(gh pr view <release-pr> --json mergeCommit --jq .mergeCommit.oid)
      $ git switch --detach "$commit"
      $ .github/scripts/create-version-branch.sh "$commit"
      $ uv run --no-project --python 3.13 -- .github/scripts/bump-next-release-on-main.sh "$commit"
      $ git switch main

* ``create-version-branch.sh`` reads the ``release: X.Y.0rc1`` subject of the
  merge commit and creates the tag ``X.Y.0rc1`` **and** the branch ``X.Y`` at
  that same commit in one push.  The branch therefore starts with zero commits
  of its own, and ``X.Y.0rc1`` is a common ancestor of both branches -- never
  tagged again from the branch.  A tag or branch that is already there is never
  moved: the script fails instead, and cutting the line again means deleting
  them first.

* ``bump-next-release-on-main.sh`` opens a pull request that freezes the
  ``NEXT_RELEASE_VERSION`` references of ``main`` to ``X.Y.0`` and advances it to
  ``X.(Y+1).0``.  For a year rollover, add ``--next <version>`` (e.g.
  ``--next 27.1.0``).  After a failure, run only this script again.

From the cut onwards the two branches follow different rules:

.. list-table::
   :header-rows: 1
   :widths: 30 70

   * - On the version branch
     - Why
   * - Fixes arrive as backport pull requests from ``main``, never as direct
       commits.
     - Every change lands on ``main`` first; see
       :doc:`/dev/version-management-and-upgrades`.
   * - The GraphQL schema may be added to, but not broken.
     - The ``supergraph.graphql`` published at the ``X.Y.0rc1`` tag is the lower
       bound the WebUI builds against for the whole line.
   * - Write the literal version the branch will ship (``added_version="X.Y.Z"``)
       instead of ``NEXT_RELEASE_VERSION``.
     - The branch inherited a placeholder pointing at a version it never
       releases.  CI rejects newly added references and leaves existing ones
       alone.
   * - The WebUI bundle is pinned by its own ``chore: update webui to <x>`` pull
       request.
     - A release commit simply carries whatever bundle the branch holds, so the
       WebUI never blocks a release.

Finally, add the new branch to the repository ruleset below.

Version branch rulesets
~~~~~~~~~~~~~~~~~~~~~~~

Backport pull requests are opened with auto-merge on, so a version branch
without required status checks would merge them untested.  Every maintained
version branch is therefore covered by the ``Standard merge rule`` ruleset on the
repository's *Settings* / *Rules* / *Rulesets* page -- the same one that protects
``main``:

.. code-block:: console

   $ gh api repos/lablup/backend.ai/rulesets --jq '.[] | "\(.id)\t\(.name)"'
   $ gh api repos/lablup/backend.ai/rulesets/<id>

Keep its ref-name list in step with ``.github/maintained-versions.yml``: add
``refs/heads/X.Y`` when the line is cut, drop it when the line retires.

Required status checks:

.. list-table::
   :header-rows: 1
   :widths: 35 30 35

   * - Check
     - Workflow
     - Covers
   * - ``lint-and-typecheck``
     - ``ci.yml``
     - Lint, BUILD files, typecheck
   * - ``test-unit-gate``, ``test-component-gate``, ``test-integration-gate``
     - ``ci.yml``
     - The three test tiers
   * - ``check-alembic-migrations``
     - ``ci.yml``
     - No pending model changes without a migration
   * - ``towncrier``
     - ``timeline-check.yml``
     - A news fragment exists (``release:`` pull requests are exempt)
   * - ``GraphQL Inspector``
     - ``update-api-schema.yml``
     - The additive-only schema rule, comparing the supergraph generated from the
       pull request with the one committed at its merge base.  This is the check run the
       ``graphql-hive/graphql-inspector`` action publishes, which carries the
       verdict -- not the ``graphql-inspector`` job that hosts it.  Its escape
       hatch is the action's built-in ``approved-breaking-change`` label, which
       has to be created on the repository the first time a breaking change is
       approved.

``update-api-schema.yml`` also has a ``check-api-schema`` job, which is not a
required check.  It fails when the committed API docs under ``docs/manager/``
differ from the ones generated from the pull request.  Its error message holds
the command that downloads the generated files; commit them to the pull request.

.. note::

   ``update-api-schema.yml`` only runs on pull requests touching
   ``src/ai/backend/manager/models/**``, ``src/ai/backend/manager/api/**``,
   ``VERSION`` or the workflow file, and skips ``backport/`` branches: the
   release compares the API docs with the previous tag instead.
   A required check that never reports leaves the pull request
   pending forever, so ``GraphQL Inspector`` can be marked required only once it
   reports on every pull request -- the way ``ci.yml`` does it with its
   ``test-*-gate`` jobs.

The rest of the ruleset matches ``main``: squash merges only, linear history, one
approving review, and no branch deletion or force push.

Backporting to legacy per-pkg repositories
~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~

* Use ``git diff`` and ``git apply`` instead of ``git cherry-pick``.

  - To perform a three-way merge for conflicts, add ``-3`` option to the ``git apply`` command.

  - You may need to rewrite some codes as the package structure differs. (The
    new mono repository has more fine-grained first party packages divided from
    the ``backend.ai-common`` package.)

* When referring the PR/issue numbers in the commit for per-pkg repositories,
  update them like ``lablup/backend.ai#NNN`` instead of ``#NNN``.

Writing a new REST API
~~~~~~~~~~~~~~~~~~~~~~

Add new endpoints to REST v2 only.  A v2 endpoint consists of the following parts:

.. list-table::
   :header-rows: 1
   :widths: 25 75

   * - Part
     - Location
   * - Handler
     - ``src/ai/backend/manager/api/rest/v2/{entity}/``
   * - Request and response models
     - ``src/ai/backend/common/dto/manager/v2/{entity}/``, shared with GraphQL
   * - Adapter
     - ``src/ai/backend/manager/api/adapters/{entity}/``, shared with GraphQL

The rules are in
`src/ai/backend/manager/api/rest/v2/AGENTS.md <https://github.com/lablup/backend.ai/blob/main/src/ai/backend/manager/api/rest/v2/AGENTS.md>`_.
