# Plugin Development Flow

1. Run `./scripts/install-plugin.sh <github-owner>/<repo-name>`, which clones the plugin repository into
   `./plugins/<repo-name>`.
2. Run `./py -m pip install -e ./plugins/<repo-name>`, which installs the plugin into the exported virtualenv. The
   components load a plugin only when it is installed.

Repeat step 2 when `pants export` recreates the virtualenv.

The mock accelerator plugin is in this repository, at `src/ai/backend/accelerator/mock`.
