"""Pass the deployment id to the model server as its served model name.

Temporary: replicas of different deployments report the same model name
(for example ``/models``), and the continuum router picks replicas by model
name only. A name that is unique per deployment keeps them apart until the
router isolates deployments itself.
"""

from __future__ import annotations

import shlex
from collections.abc import Mapping
from typing import Final

from ai.backend.common.config import ModelDefinition
from ai.backend.common.data.entity.deployment import DeploymentID

# ponytail: names are hardcoded because the router fix will remove this module;
# a column on runtime_variants if it has to stay.
SERVED_MODEL_NAME_OPTIONS: Final[Mapping[str, str]] = {
    "vllm": "--served-model-name",
    "sglang": "--served-model-name",
    "mlxcel": "--alias",
}


def with_served_model_name(
    model_definition: ModelDefinition,
    runtime_variant_name: str,
    deployment_id: DeploymentID,
) -> ModelDefinition:
    """Append the variant's served-name option to each model's start command.

    A variant without an option, an empty start command (the agent falls back
    to the image command) and a start command that already sets the option are
    left as they are.
    """
    option = SERVED_MODEL_NAME_OPTIONS.get(runtime_variant_name)
    if option is None:
        return model_definition
    suffix = shlex.join([option, str(deployment_id)])
    models = []
    for model in model_definition.models:
        service = model.service
        if (
            service is None
            or not service.start_command
            or option in shlex.split(service.start_command)
        ):
            models.append(model)
            continue
        new_service = service.model_copy(
            update={"start_command": f"{service.start_command} {suffix}"}
        )
        models.append(model.model_copy(update={"service": new_service}))
    return model_definition.model_copy(update={"models": models})
