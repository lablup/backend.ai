"""V2 REST API CLI command group.

Registers config/login commands, the admin sub-group, and all entity
sub-groups under ``backend.ai v2 {entity} {command}``.

Entity names are singular (domain, user, project, agent).
Admin-only commands live under ``backend.ai v2 admin {entity} {command}``.
"""

from __future__ import annotations

import click

from ai.backend.common.cli import LazyGroup

from .admin import admin
from .config_cmd import config
from .gql_cmd import gql
from .helpers import PROFILE_META_KEY
from .login_cmd import login, logout
from .my import my
from .profile_cmd import profile
from .public import public


@click.group()
@click.option(
    "--profile",
    "profile_name",
    default=None,
    metavar="NAME",
    help="Profile to use. Overrides BACKEND_PROFILE and the current profile.",
)
@click.pass_context
def v2(ctx: click.Context, profile_name: str | None) -> None:
    """V2 REST API commands."""
    ctx.meta[PROFILE_META_KEY] = profile_name
    # The real entry point for `./bai v2 ...` is the `LazyGroup` wrapper in
    # `client/cli/__init__.py`, because `LazyGroup` does not delegate
    # `MultiCommand.invoke` to the underlying group. This callback only runs
    # when the inner group is invoked directly (e.g. tests, REPL), so we
    # mirror the wrapper's `.env` auto-load here as a safety net.
    # `load_dotenv` is idempotent — running on both paths is harmless.
    from dotenv import find_dotenv, load_dotenv

    load_dotenv(dotenv_path=find_dotenv(usecwd=True), override=True)


# Infrastructure commands
v2.add_command(config)
v2.add_command(profile)
v2.add_command(login)
v2.add_command(logout)
v2.add_command(gql)

# Admin group — contains admin-only commands per entity
v2.add_command(admin)

# My group — contains self-service commands per entity
v2.add_command(my)

# Public group — contains anonymous commands per entity, usable without credentials
v2.add_command(public)


# Entity sub-groups — lazy loaded to avoid heavy imports at startup.
# Names are singular following the pattern: ./bai [admin] {entity} {operation}


@v2.group(
    cls=LazyGroup,
    import_name="ai.backend.client.cli.v2.app_config_fragment:app_config_fragment",
    name="app-config-fragment",
)
def app_config_fragment() -> None:
    """App config fragment commands."""


@v2.group(
    cls=LazyGroup,
    import_name="ai.backend.client.cli.v2.auto_generated_file:auto_generated_file",
    name="auto-generated-file",
)
def auto_generated_file() -> None:
    """Auto-generated file commands."""


@v2.group(cls=LazyGroup, import_name="ai.backend.client.cli.v2.domain:domain")
def domain() -> None:
    """Domain commands."""


@v2.group(cls=LazyGroup, import_name="ai.backend.client.cli.v2.user:user")
def user() -> None:
    """User commands."""


@v2.group(cls=LazyGroup, import_name="ai.backend.client.cli.v2.project:project")
def project() -> None:
    """Project commands."""


@v2.group(cls=LazyGroup, import_name="ai.backend.client.cli.v2.agent:agent")
def agent() -> None:
    """Agent commands (use 'admin agent' for all operations)."""


@v2.group(cls=LazyGroup, import_name="ai.backend.client.cli.v2.image:image")
def image() -> None:
    """Image commands (use 'admin image' or 'my image' for all operations)."""


@v2.group(cls=LazyGroup, import_name="ai.backend.client.cli.v2.session:session")
def session() -> None:
    """Session commands."""


@v2.group(cls=LazyGroup, import_name="ai.backend.client.cli.v2.deployment:deployment")
def deployment() -> None:
    """Deployment commands."""


# ------------------------------------------------------------------ Artifact & registries


@v2.group(cls=LazyGroup, import_name="ai.backend.client.cli.v2.artifact:artifact")
def artifact() -> None:
    """Artifact commands."""


@v2.group(
    cls=LazyGroup,
    import_name="ai.backend.client.cli.v2.artifact_registry:artifact_registry",
)
def artifact_registry() -> None:
    """Artifact registry commands."""


@v2.group(
    cls=LazyGroup,
    import_name="ai.backend.client.cli.v2.container_registry:container_registry",
)
def container_registry() -> None:
    """Container registry commands."""


@v2.group(
    cls=LazyGroup,
    import_name="ai.backend.client.cli.v2.huggingface_registry:huggingface_registry",
)
def huggingface_registry() -> None:
    """HuggingFace registry commands."""


@v2.group(
    cls=LazyGroup,
    import_name="ai.backend.client.cli.v2.reservoir_registry:reservoir_registry",
)
def reservoir_registry() -> None:
    """Reservoir registry commands."""


@v2.group(
    cls=LazyGroup,
    import_name="ai.backend.client.cli.v2.service_catalog:service_catalog",
)
def service_catalog() -> None:
    """Service catalog commands (use 'admin service-catalog' for all operations)."""


# ------------------------------------------------------------------ Runtime Variants


@v2.group(
    cls=LazyGroup,
    import_name="ai.backend.client.cli.v2.runtime_variant:runtime_variant",
    name="runtime-variant",
)
def runtime_variant() -> None:
    """Runtime variant commands."""


@v2.group(
    cls=LazyGroup,
    import_name="ai.backend.client.cli.v2.runtime_variant_preset:runtime_variant_preset",
    name="runtime-variant-preset",
)
def runtime_variant_preset() -> None:
    """Runtime variant preset commands."""


@v2.group(
    cls=LazyGroup,
    import_name="ai.backend.client.cli.v2.system_session_environ:system_session_environ",
    name="system-session-environ",
)
def system_session_environ() -> None:
    """System session environ commands."""


# ------------------------------------------------------------------ Model Store


@v2.group(
    cls=LazyGroup,
    import_name="ai.backend.client.cli.v2.model_card:model_card",
    name="model-card",
)
def model_card() -> None:
    """Model card commands."""


# ------------------------------------------------------------------ Storage


@v2.group(cls=LazyGroup, import_name="ai.backend.client.cli.v2.vfolder:vfolder")
def vfolder() -> None:
    """VFolder commands."""


@v2.group(cls=LazyGroup, import_name="ai.backend.client.cli.v2.vfs_storage:vfs_storage")
def vfs_storage() -> None:
    """VFS storage commands."""


@v2.group(
    cls=LazyGroup,
    import_name="ai.backend.client.cli.v2.storage_namespace:storage_namespace",
)
def storage_namespace() -> None:
    """Storage namespace commands."""


@v2.group(cls=LazyGroup, import_name="ai.backend.client.cli.v2.object_storage:object_storage")
def object_storage() -> None:
    """Object storage commands."""


# ------------------------------------------------------------------ RBAC & resources


@v2.group(
    cls=LazyGroup,
    import_name="ai.backend.client.cli.v2.entity_label:entity_label",
    name="entity-label",
)
def entity_label() -> None:
    """Entity label commands."""


@v2.group(cls=LazyGroup, import_name="ai.backend.client.cli.v2.ssh_key:ssh_key", name="ssh-key")
def ssh_key() -> None:
    """SSH key commands."""


@v2.group(
    cls=LazyGroup,
    import_name="ai.backend.client.cli.v2.login_client_type.commands:login_client_type",
    name="login-client-type",
)
def login_client_type() -> None:
    """Read-only commands for inspecting registered login client types."""


@v2.group(
    cls=LazyGroup,
    import_name="ai.backend.client.cli.v2.entity_type.commands:entity_type",
    name="entity-type",
)
def entity_type() -> None:
    """Read-only commands for inspecting the entity types a request may name."""


@v2.group(cls=LazyGroup, import_name="ai.backend.client.cli.v2.rbac:rbac")
def rbac() -> None:
    """RBAC commands."""


@v2.group(
    cls=LazyGroup,
    import_name="ai.backend.client.cli.v2.resource_allocation:resource_allocation",
    name="resource-allocation",
)
def resource_allocation() -> None:
    """Resource allocation commands."""


@v2.group(
    cls=LazyGroup,
    import_name="ai.backend.client.cli.v2.resource_group:resource_group",
    name="resource-group",
)
def resource_group() -> None:
    """Resource group commands (use 'admin resource-group' for all operations)."""


@v2.group(cls=LazyGroup, import_name="ai.backend.client.cli.v2.resource_slot:resource_slot")
def resource_slot() -> None:
    """Resource slot commands."""


@v2.group(cls=LazyGroup, import_name="ai.backend.client.cli.v2.resource_usage:resource_usage")
def resource_usage() -> None:
    """Resource usage commands."""


# ------------------------------------------------------------------ Monitoring & history


@v2.group(cls=LazyGroup, import_name="ai.backend.client.cli.v2.audit_log:audit_log")
def audit_log() -> None:
    """Audit log commands."""


@v2.group(
    cls=LazyGroup,
    import_name="ai.backend.client.cli.v2.entity_share:entity_share",
    name="entity-share",
)
def entity_share() -> None:
    """Entity share commands."""


@v2.group(
    cls=LazyGroup,
    import_name="ai.backend.client.cli.v2.idle_checker_assignment:idle_checker_assignment",
    name="idle-checker-assignment",
)
def idle_checker_assignment() -> None:
    """Idle checker assignment commands."""


@v2.group(
    cls=LazyGroup,
    import_name="ai.backend.client.cli.v2.scheduling_history:scheduling_history",
)
def scheduling_history() -> None:
    """Scheduling history commands."""


@v2.group(cls=LazyGroup, import_name="ai.backend.client.cli.v2.fair_share:fair_share")
def fair_share() -> None:
    """Fair share commands."""


@v2.group(cls=LazyGroup, import_name="ai.backend.client.cli.v2.notification:notification")
def notification() -> None:
    """Notification commands."""


@v2.group(
    cls=LazyGroup,
    import_name="ai.backend.client.cli.v2.prometheus_query_preset:prometheus_query_preset",
    name="prometheus-query-definition",
)
def prometheus_query_preset() -> None:
    """Prometheus query definition commands."""


@v2.group(
    cls=LazyGroup,
    import_name="ai.backend.client.cli.v2.prometheus_query_preset_category:prometheus_query_preset_category",
    name="prometheus-query-definition-category",
)
def prometheus_query_preset_category() -> None:
    """Prometheus query definition category commands."""
