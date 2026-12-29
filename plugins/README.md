# Plugin Development Flow

Run `./scripts/install-plugin.sh <github-owner>/<repo-name>`.

The script clones the plugin repository into `./plugins/<repo-name>`. Installing it into the virtualenv is not
necessary: `ai.backend.plugin.entrypoint` finds the plugin by scanning the `setup.cfg` and `BUILD` files under
`./plugins`.

The mock accelerator plugin is in this repository, at `src/ai/backend/accelerator/mock`.
