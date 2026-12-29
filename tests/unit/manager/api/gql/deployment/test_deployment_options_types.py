from __future__ import annotations

from ai.backend.manager.api.gql.deployment.types.deployment_options import (
    DeploymentHandlerOptionsInputGQL,
    DeploymentOptionsInputGQL,
)


class TestDeploymentHandlerOptionsInputGQL:
    def test_omitted_fields_use_dto_defaults(self) -> None:
        dto = DeploymentHandlerOptionsInputGQL().to_pydantic()

        assert dto.default.timeout_sec is None
        assert dto.default.max_retry_count is None
        assert dto.by_handler == []

    def test_omitted_fields_in_options_input(self) -> None:
        dto = DeploymentOptionsInputGQL(
            handler_options=DeploymentHandlerOptionsInputGQL(),
        ).to_pydantic()

        assert dto.handler_options.by_handler == []
        assert dto.handler_options.default.timeout_sec is None
