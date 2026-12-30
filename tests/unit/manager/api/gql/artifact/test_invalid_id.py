from __future__ import annotations

from unittest.mock import MagicMock

import pytest

from ai.backend.manager.api.gql.schema import schema


class TestInvalidId:
    """A malformed id is the caller's mistake, not an internal error"""

    @pytest.fixture
    def context(self) -> MagicMock:
        context = MagicMock()
        context.config_provider.config.api.max_gql_query_depth = None
        return context

    @pytest.mark.parametrize(
        ("mutation", "mutation_input"),
        [
            ("scanArtifacts", '{registryId: "bad-id", limit: 1}'),
            ("importArtifacts", '{artifactRevisionIds: ["bad-id"]}'),
            ("importArtifacts", '{artifactRevisionIds: [], vfolderId: "bad-id"}'),
            ("delegateScanArtifacts", '{delegatorReservoirId: "bad-id", limit: 1}'),
            ("delegateImportArtifacts", '{artifactRevisionIds: ["bad-id"]}'),
            (
                "delegateImportArtifacts",
                '{artifactRevisionIds: [], delegatorReservoirId: "bad-id"}',
            ),
            ("updateArtifact", '{artifactId: "bad-id"}'),
            ("approveArtifactRevision", '{artifactRevisionId: "bad-id"}'),
            ("rejectArtifactRevision", '{artifactRevisionId: "bad-id"}'),
            ("cancelImportArtifact", '{artifactRevisionId: "bad-id"}'),
            ("cleanupArtifactRevisions", '{artifactRevisionIds: ["bad-id"]}'),
            ("deleteArtifacts", '{artifactIds: ["bad-id"]}'),
        ],
    )
    async def test_mutation_names_the_invalid_id(
        self, context: MagicMock, mutation: str, mutation_input: str
    ) -> None:
        result = await schema.execute(
            f"mutation {{ {mutation}(input: {mutation_input}) {{ __typename }} }}",
            context_value=context,
        )

        assert result.errors is not None
        [error] = result.errors
        assert error.extensions is not None
        assert error.extensions["code"] == "api_generic_invalid-parameters"
        assert "Invalid id: bad-id" in error.message
