"""
Tests for ArtifactRepository artifact revision functionality.
Tests the repository layer with real database operations for artifact revisions.
"""

from __future__ import annotations

import uuid
from collections.abc import AsyncGenerator
from dataclasses import dataclass
from datetime import UTC, datetime

import pytest
import sqlalchemy as sa

from ai.backend.common.data.artifact.types import (
    ArtifactRegistryType,
    VerificationStepResult,
    VerifierResult,
)
from ai.backend.common.data.entity.artifact_revision import ArtifactRevisionID
from ai.backend.common.data.storage.registries.types import ModelData
from ai.backend.manager.data.artifact.types import (
    ArtifactAvailability,
    ArtifactRevisionData,
    ArtifactStatus,
    ArtifactType,
)
from ai.backend.manager.errors.artifact import (
    ArtifactRevisionImportInProgressError,
    ArtifactRevisionNotFoundError,
)
from ai.backend.manager.errors.base.field import FieldNotFoundError
from ai.backend.manager.models.agent.row import AgentRow
from ai.backend.manager.models.artifact.row import ArtifactRow
from ai.backend.manager.models.artifact_revision.queriers import ArtifactRevisionQuerier
from ai.backend.manager.models.artifact_revision.row import ArtifactRevisionRow
from ai.backend.manager.models.artifact_revision.searchers import ArtifactRevisionSearcher
from ai.backend.manager.models.container_registry.row import ContainerRegistryRow
from ai.backend.manager.models.deployment_auto_scaling_policy.row import (
    DeploymentAutoScalingPolicyRow,
)
from ai.backend.manager.models.deployment_policy.row import DeploymentPolicyRow
from ai.backend.manager.models.deployment_revision.row import DeploymentRevisionRow
from ai.backend.manager.models.deployment_revision_preset.row import DeploymentRevisionPresetRow
from ai.backend.manager.models.domain.row import DomainRow
from ai.backend.manager.models.endpoint.row import EndpointRow
from ai.backend.manager.models.image.row import ImageRow
from ai.backend.manager.models.kernel.row import KernelRow
from ai.backend.manager.models.project.row import ProjectRow
from ai.backend.manager.models.rbac_models.role.row import RoleRow
from ai.backend.manager.models.rbac_models.user_role.row import UserRoleRow
from ai.backend.manager.models.replica_group.row import ReplicaGroupRow
from ai.backend.manager.models.resource_group.row import ResourceGroupRow
from ai.backend.manager.models.resource_policy.row import (
    KeyPairResourcePolicyRow,
    ProjectResourcePolicyRow,
    UserResourcePolicyRow,
)
from ai.backend.manager.models.resource_preset.row import ResourcePresetRow
from ai.backend.manager.models.routing.row import RoutingRow
from ai.backend.manager.models.runtime_variant.row import RuntimeVariantRow
from ai.backend.manager.models.session.row import SessionRow
from ai.backend.manager.models.specs.pagination import OffsetPagination
from ai.backend.manager.models.user.row import UserRow
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.models.vfolder.row import VFolderRow
from ai.backend.manager.repositories.artifact.repository import ArtifactRepository
from ai.backend.manager.repositories.ops.repository import OpsRepository
from ai.backend.manager.repositories.ops.v2.provider import V2DBOpsProvider
from ai.backend.testutils.db import with_tables


@dataclass
class ArtifactIdFilteringFixture:
    target_artifact_id: uuid.UUID
    target_revision_ids: list[uuid.UUID]
    other_revision_id: uuid.UUID


class TestArtifactRevisionRepository:
    """Test cases for ArtifactRepository artifact revision methods"""

    # =========================================================================
    # Fixtures
    # =========================================================================

    @pytest.fixture
    async def db_with_cleanup(
        self,
        database_connection: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[ExtendedAsyncSAEngine]:
        """Database connection with tables created. TRUNCATE CASCADE handles cleanup."""
        async with with_tables(
            database_connection,
            [
                # Base rows in FK dependency order (parents before children)
                DomainRow,
                ResourceGroupRow,
                UserResourcePolicyRow,
                ProjectResourcePolicyRow,
                KeyPairResourcePolicyRow,
                RoleRow,
                UserRoleRow,
                UserRow,
                ProjectRow,
                ContainerRegistryRow,
                ImageRow,
                VFolderRow,
                EndpointRow,
                DeploymentPolicyRow,
                DeploymentAutoScalingPolicyRow,
                RuntimeVariantRow,
                DeploymentRevisionPresetRow,
                DeploymentRevisionRow,
                SessionRow,
                AgentRow,
                KernelRow,
                ReplicaGroupRow,
                RoutingRow,
                ResourcePresetRow,
                # Test-specific rows
                ArtifactRow,
                ArtifactRevisionRow,
            ],
        ):
            yield database_connection

    @pytest.fixture
    def test_registry_id(self) -> uuid.UUID:
        """Return a test registry UUID (no actual registry row needed due to no FK constraint)"""
        return uuid.uuid4()

    @pytest.fixture
    async def sample_artifact_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_registry_id: uuid.UUID,
    ) -> AsyncGenerator[uuid.UUID]:
        """Create sample artifact directly in DB and return its ID"""
        artifact_id = uuid.uuid4()

        async with db_with_cleanup.begin_session() as db_sess:
            artifact = ArtifactRow(
                id=artifact_id,
                name="microsoft/DialoGPT-medium",
                type=ArtifactType.MODEL,
                registry_id=test_registry_id,
                registry_type=ArtifactRegistryType.HUGGINGFACE.value,
                source_registry_id=test_registry_id,
                source_registry_type=ArtifactRegistryType.HUGGINGFACE.value,
                description="A conversational AI model",
                readonly=True,
                availability=ArtifactAvailability.ALIVE.value,
            )
            db_sess.add(artifact)
            await db_sess.flush()

        yield artifact_id

    @pytest.fixture
    async def sample_revision_id(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        sample_artifact_id: uuid.UUID,
    ) -> AsyncGenerator[uuid.UUID]:
        """Create sample artifact revision directly in DB and return its ID"""
        revision_id = uuid.uuid4()

        async with db_with_cleanup.begin_session() as db_sess:
            revision = ArtifactRevisionRow(
                id=revision_id,
                artifact_id=sample_artifact_id,
                version="main",
                readme="# DialoGPT-medium\n\nA conversational AI model.",
                size=1024000,
                status=ArtifactStatus.AVAILABLE.value,
            )
            db_sess.add(revision)
            await db_sess.flush()

        yield revision_id

    @pytest.fixture
    async def sample_revisions_for_artifact_id_filtering(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        test_registry_id: uuid.UUID,
    ) -> AsyncGenerator[ArtifactIdFilteringFixture]:
        """Create two artifacts with revisions for artifact_id filtering test."""
        fixture = ArtifactIdFilteringFixture(
            target_artifact_id=uuid.uuid4(),
            target_revision_ids=[uuid.uuid4(), uuid.uuid4()],
            other_revision_id=uuid.uuid4(),
        )
        other_artifact_id = uuid.uuid4()

        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ArtifactRow(
                    id=fixture.target_artifact_id,
                    name="target/artifact",
                    type=ArtifactType.MODEL,
                    registry_id=test_registry_id,
                    registry_type=ArtifactRegistryType.HUGGINGFACE.value,
                    source_registry_id=test_registry_id,
                    source_registry_type=ArtifactRegistryType.HUGGINGFACE.value,
                    readonly=True,
                    availability=ArtifactAvailability.ALIVE.value,
                )
            )
            db_sess.add(
                ArtifactRow(
                    id=other_artifact_id,
                    name="other/artifact",
                    type=ArtifactType.MODEL,
                    registry_id=test_registry_id,
                    registry_type=ArtifactRegistryType.HUGGINGFACE.value,
                    source_registry_id=test_registry_id,
                    source_registry_type=ArtifactRegistryType.HUGGINGFACE.value,
                    readonly=True,
                    availability=ArtifactAvailability.ALIVE.value,
                )
            )
            await db_sess.flush()
            for rid in fixture.target_revision_ids:
                db_sess.add(
                    ArtifactRevisionRow(
                        id=rid,
                        artifact_id=fixture.target_artifact_id,
                        version=f"v{rid.hex[:4]}",
                        size=1024,
                        status=ArtifactStatus.AVAILABLE.value,
                    )
                )
            db_sess.add(
                ArtifactRevisionRow(
                    id=fixture.other_revision_id,
                    artifact_id=other_artifact_id,
                    version="v1.0",
                    size=1024,
                    status=ArtifactStatus.AVAILABLE.value,
                )
            )
            await db_sess.flush()

        yield fixture

    @pytest.fixture
    async def sample_revisions_for_filtering(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        sample_artifact_id: uuid.UUID,
    ) -> AsyncGenerator[dict[ArtifactStatus, uuid.UUID]]:
        """Create sample revisions with different statuses for filter testing"""
        revision_map: dict[ArtifactStatus, uuid.UUID] = {}
        statuses = [
            ArtifactStatus.AVAILABLE,
            ArtifactStatus.SCANNED,
            ArtifactStatus.PULLING,
            ArtifactStatus.NEEDS_APPROVAL,
        ]

        async with db_with_cleanup.begin_session() as db_sess:
            for i, status in enumerate(statuses):
                revision_id = uuid.uuid4()
                revision = ArtifactRevisionRow(
                    id=revision_id,
                    artifact_id=sample_artifact_id,
                    version=f"status-test-v{i}",
                    readme=f"# Revision with status {status.value}",
                    size=1024000 + i * 1000,
                    status=status.value,
                )
                db_sess.add(revision)
                revision_map[status] = revision_id
            await db_sess.flush()

        yield revision_map

    @pytest.fixture
    async def sample_revisions_for_ordering(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        sample_artifact_id: uuid.UUID,
    ) -> AsyncGenerator[list[uuid.UUID]]:
        """Create sample revisions with predictable versions for ordering tests"""
        revision_ids = []
        versions = ["v1.0.0", "v2.0.0", "v3.0.0", "v0.1.0"]

        async with db_with_cleanup.begin_session() as db_sess:
            for version in versions:
                revision_id = uuid.uuid4()
                revision = ArtifactRevisionRow(
                    id=revision_id,
                    artifact_id=sample_artifact_id,
                    version=version,
                    readme=f"# Version {version}",
                    size=1024000,
                    status=ArtifactStatus.AVAILABLE.value,
                )
                db_sess.add(revision)
                revision_ids.append(revision_id)
            await db_sess.flush()

        yield revision_ids

    @pytest.fixture
    async def sample_revisions_for_pagination(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        sample_artifact_id: uuid.UUID,
    ) -> AsyncGenerator[list[uuid.UUID]]:
        """Create 25 sample revisions for pagination testing"""
        revision_ids = []
        now = datetime.now(UTC)

        async with db_with_cleanup.begin_session() as db_sess:
            for i in range(25):
                revision_id = uuid.uuid4()
                revision = ArtifactRevisionRow(
                    id=revision_id,
                    artifact_id=sample_artifact_id,
                    version=f"v{i:02d}",
                    readme=f"# Version {i}",
                    size=1024000 + i * 1000,
                    status=ArtifactStatus.AVAILABLE.value,
                    created_at=now,
                    updated_at=now,
                )
                db_sess.add(revision)
                revision_ids.append(revision_id)
            await db_sess.flush()

        yield revision_ids

    @pytest.fixture
    async def sample_revisions_for_combined_query(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        sample_artifact_id: uuid.UUID,
    ) -> AsyncGenerator[list[uuid.UUID]]:
        """Create sample revisions for combined pagination, filter, and ordering tests"""
        revision_ids = []
        # Create 8 AVAILABLE revisions and 4 SCANNED revisions
        statuses = [ArtifactStatus.AVAILABLE] * 8 + [ArtifactStatus.SCANNED] * 4

        async with db_with_cleanup.begin_session() as db_sess:
            for i, status in enumerate(statuses):
                revision_id = uuid.uuid4()
                revision = ArtifactRevisionRow(
                    id=revision_id,
                    artifact_id=sample_artifact_id,
                    version=f"v{i:02d}.0.0",
                    readme=f"# Version {i}",
                    size=1024000 + i * 10000,
                    status=status.value,
                )
                db_sess.add(revision)
                revision_ids.append(revision_id)
            await db_sess.flush()

        yield revision_ids

    @pytest.fixture
    async def artifact_repository(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> AsyncGenerator[ArtifactRepository]:
        """Create ArtifactRepository instance with database"""
        repo = ArtifactRepository(db_with_cleanup, V2DBOpsProvider(db_with_cleanup))
        yield repo

    @pytest.fixture
    def revision_ops(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> OpsRepository[ArtifactRevisionData]:
        """Ops-backed repository for artifact revision reads"""
        return OpsRepository(V2DBOpsProvider(db_with_cleanup))

    # =========================================================================
    # Tests - Get
    # =========================================================================

    async def test_get_artifact_revision_by_id(
        self,
        artifact_repository: ArtifactRepository,
        revision_ops: OpsRepository[ArtifactRevisionData],
        sample_revision_id: uuid.UUID,
    ) -> None:
        """Test retrieving artifact revision by ID"""
        revision = await revision_ops.get_field(
            ArtifactRevisionQuerier(revision_id=ArtifactRevisionID(sample_revision_id))
        )

        assert revision is not None
        assert revision.id == sample_revision_id
        assert revision.version == "main"

    async def test_get_artifact_revision_by_id_not_found(
        self,
        artifact_repository: ArtifactRepository,
        revision_ops: OpsRepository[ArtifactRevisionData],
    ) -> None:
        """Test retrieving non-existent artifact revision raises error"""
        with pytest.raises(FieldNotFoundError):
            await revision_ops.get_field(
                ArtifactRevisionQuerier(revision_id=ArtifactRevisionID(uuid.uuid4()))
            )

    async def test_get_artifact_revision(
        self,
        artifact_repository: ArtifactRepository,
        sample_artifact_id: uuid.UUID,
        sample_revision_id: uuid.UUID,
    ) -> None:
        """Test retrieving artifact revision by artifact_id and version"""
        revision = await artifact_repository.get_artifact_revision(sample_artifact_id, "main")

        assert revision is not None
        assert revision.id == sample_revision_id
        assert revision.artifact_id == sample_artifact_id
        assert revision.version == "main"

    # =========================================================================
    # Tests - Search with filtering
    # =========================================================================

    async def test_search_artifact_revisions_filter_by_status(
        self,
        artifact_repository: ArtifactRepository,
        sample_revisions_for_filtering: dict[ArtifactStatus, uuid.UUID],
    ) -> None:
        """Test searching artifact revisions filtered by status returns only matching revisions"""
        searcher = ArtifactRevisionSearcher(
            pagination=OffsetPagination(limit=10, offset=0),
            conditions=[
                lambda: ArtifactRevisionRow.status == ArtifactStatus.AVAILABLE.value,
            ],
            orders=[],
        )

        result = await artifact_repository.search_artifact_revisions(searcher=searcher)

        result_revision_ids = [revision.id for revision in result.items]
        assert sample_revisions_for_filtering[ArtifactStatus.AVAILABLE] in result_revision_ids
        assert sample_revisions_for_filtering[ArtifactStatus.SCANNED] not in result_revision_ids
        assert sample_revisions_for_filtering[ArtifactStatus.PULLING] not in result_revision_ids

    async def test_search_artifact_revisions_filter_by_artifact_id(
        self,
        artifact_repository: ArtifactRepository,
        sample_revisions_for_artifact_id_filtering: ArtifactIdFilteringFixture,
    ) -> None:
        """Test artifact_id filter condition on search_artifact_revisions."""
        fixture = sample_revisions_for_artifact_id_filtering

        searcher = ArtifactRevisionSearcher(
            pagination=OffsetPagination(limit=10, offset=0),
            conditions=[
                lambda: ArtifactRevisionRow.artifact_id == fixture.target_artifact_id,
            ],
            orders=[],
        )

        result = await artifact_repository.search_artifact_revisions(searcher=searcher)

        assert result.total_count == len(fixture.target_revision_ids)
        result_ids = {r.id for r in result.items}
        assert all(rid in result_ids for rid in fixture.target_revision_ids)
        assert fixture.other_revision_id not in result_ids

    # =========================================================================
    # Tests - Search with ordering
    # =========================================================================

    async def test_search_artifact_revisions_order_by_version_ascending(
        self,
        artifact_repository: ArtifactRepository,
        sample_revisions_for_ordering: list[uuid.UUID],
    ) -> None:
        """Test searching artifact revisions ordered by version ascending"""
        searcher = ArtifactRevisionSearcher(
            pagination=OffsetPagination(limit=10, offset=0),
            conditions=[],
            orders=[ArtifactRevisionRow.version.asc()],
        )

        result = await artifact_repository.search_artifact_revisions(searcher=searcher)

        result_versions = [revision.version for revision in result.items]
        assert result_versions == sorted(result_versions)
        assert result_versions[0] == "v0.1.0"
        assert result_versions[-1] == "v3.0.0"

    async def test_search_artifact_revisions_order_by_version_descending(
        self,
        artifact_repository: ArtifactRepository,
        sample_revisions_for_ordering: list[uuid.UUID],
    ) -> None:
        """Test searching artifact revisions ordered by version descending"""
        searcher = ArtifactRevisionSearcher(
            pagination=OffsetPagination(limit=10, offset=0),
            conditions=[],
            orders=[ArtifactRevisionRow.version.desc()],
        )

        result = await artifact_repository.search_artifact_revisions(searcher=searcher)

        result_versions = [revision.version for revision in result.items]
        assert result_versions == sorted(result_versions, reverse=True)
        assert result_versions[0] == "v3.0.0"
        assert result_versions[-1] == "v0.1.0"

    async def test_search_artifact_revisions_order_by_size(
        self,
        artifact_repository: ArtifactRepository,
        sample_revisions_for_pagination: list[uuid.UUID],
    ) -> None:
        """Test searching artifact revisions ordered by size descending"""
        searcher = ArtifactRevisionSearcher(
            pagination=OffsetPagination(limit=10, offset=0),
            conditions=[],
            orders=[ArtifactRevisionRow.size.desc()],
        )

        result = await artifact_repository.search_artifact_revisions(searcher=searcher)

        result_sizes = [revision.size for revision in result.items if revision.size is not None]
        assert result_sizes == sorted(result_sizes, reverse=True)

    # =========================================================================
    # Tests - Search with pagination
    # =========================================================================

    async def test_search_artifact_revisions_offset_pagination_first_page(
        self,
        artifact_repository: ArtifactRepository,
        sample_revisions_for_pagination: list[uuid.UUID],
    ) -> None:
        """Test first page of offset-based pagination"""
        searcher = ArtifactRevisionSearcher(
            pagination=OffsetPagination(limit=10, offset=0),
            conditions=[],
            orders=[],
        )

        result = await artifact_repository.search_artifact_revisions(searcher=searcher)

        assert len(result.items) == 10
        assert result.total_count == 25

    async def test_search_artifact_revisions_offset_pagination_second_page(
        self,
        artifact_repository: ArtifactRepository,
        sample_revisions_for_pagination: list[uuid.UUID],
    ) -> None:
        """Test second page of offset-based pagination"""
        searcher = ArtifactRevisionSearcher(
            pagination=OffsetPagination(limit=10, offset=10),
            conditions=[],
            orders=[],
        )

        result = await artifact_repository.search_artifact_revisions(searcher=searcher)

        assert len(result.items) == 10
        assert result.total_count == 25

    async def test_search_artifact_revisions_offset_pagination_last_page(
        self,
        artifact_repository: ArtifactRepository,
        sample_revisions_for_pagination: list[uuid.UUID],
    ) -> None:
        """Test last page of offset-based pagination with partial results"""
        searcher = ArtifactRevisionSearcher(
            pagination=OffsetPagination(limit=10, offset=20),
            conditions=[],
            orders=[],
        )

        result = await artifact_repository.search_artifact_revisions(searcher=searcher)

        assert len(result.items) == 5
        assert result.total_count == 25

    # =========================================================================
    # Tests - Search with combined query
    # =========================================================================

    async def test_search_artifact_revisions_with_pagination_filter_and_order(
        self,
        artifact_repository: ArtifactRepository,
        sample_revisions_for_combined_query: list[uuid.UUID],
    ) -> None:
        """Test searching artifact revisions with pagination, filter condition, and ordering combined"""
        # Filter: only AVAILABLE revisions
        # Order: by version descending
        # Pagination: limit 3, offset 2
        searcher = ArtifactRevisionSearcher(
            pagination=OffsetPagination(limit=3, offset=2),
            conditions=[
                lambda: ArtifactRevisionRow.status == ArtifactStatus.AVAILABLE.value,
            ],
            orders=[ArtifactRevisionRow.version.desc()],
        )

        result = await artifact_repository.search_artifact_revisions(searcher=searcher)

        # Total AVAILABLE revisions: 8, so total_count should be 8
        assert result.total_count == 8
        # With limit=3, offset=2, we get items at indices 2, 3, 4 of sorted results
        assert len(result.items) == 3

        # Verify ordering is descending
        result_versions = [revision.version for revision in result.items]
        assert result_versions == sorted(result_versions, reverse=True)

        # Verify all returned items are AVAILABLE
        for revision in result.items:
            assert revision.status == ArtifactStatus.AVAILABLE

    # =========================================================================
    # Tests - Update
    # =========================================================================

    async def test_update_artifact_revision_status(
        self,
        artifact_repository: ArtifactRepository,
        revision_ops: OpsRepository[ArtifactRevisionData],
        sample_revision_id: uuid.UUID,
    ) -> None:
        """Test updating artifact revision status"""
        updated_revision_id = await artifact_repository.update_artifact_revision_status(
            sample_revision_id, ArtifactStatus.VERIFYING
        )

        assert updated_revision_id == sample_revision_id

        # Verify status was updated
        revision = await revision_ops.get_field(
            ArtifactRevisionQuerier(revision_id=ArtifactRevisionID(sample_revision_id))
        )
        assert revision.status == ArtifactStatus.VERIFYING

    async def test_mark_artifact_revision_pulling(
        self,
        artifact_repository: ArtifactRepository,
        revision_ops: OpsRepository[ArtifactRevisionData],
        sample_revision_id: uuid.UUID,
    ) -> None:
        await artifact_repository.mark_artifact_revision_pulling(
            ArtifactRevisionID(sample_revision_id)
        )

        revision = await revision_ops.get_field(
            ArtifactRevisionQuerier(revision_id=ArtifactRevisionID(sample_revision_id))
        )
        assert revision.status == ArtifactStatus.PULLING

    @pytest.fixture(
        params=[ArtifactStatus.PULLING, ArtifactStatus.VERIFYING], ids=["pulling", "verifying"]
    )
    async def revision_already_importing(
        self,
        request: pytest.FixtureRequest,
        db_with_cleanup: ExtendedAsyncSAEngine,
        sample_artifact_id: uuid.UUID,
    ) -> ArtifactRevisionData:
        revision_id = uuid.uuid4()
        async with db_with_cleanup.begin_session() as db_sess:
            db_sess.add(
                ArtifactRevisionRow(
                    id=revision_id,
                    artifact_id=sample_artifact_id,
                    version="main",
                    readme="",
                    size=1024,
                    status=request.param.value,
                )
            )
            await db_sess.flush()
        return await OpsRepository(V2DBOpsProvider(db_with_cleanup)).get_field(
            ArtifactRevisionQuerier(revision_id=ArtifactRevisionID(revision_id))
        )

    async def test_mark_artifact_revision_pulling_rejects_a_revision_already_importing(
        self,
        artifact_repository: ArtifactRepository,
        revision_ops: OpsRepository[ArtifactRevisionData],
        revision_already_importing: ArtifactRevisionData,
    ) -> None:
        with pytest.raises(ArtifactRevisionImportInProgressError):
            await artifact_repository.mark_artifact_revision_pulling(revision_already_importing.id)

        revision = await revision_ops.get_field(
            ArtifactRevisionQuerier(revision_id=revision_already_importing.id)
        )
        assert revision.status == revision_already_importing.status

    async def test_mark_artifact_revision_pulling_of_a_missing_revision_raises_not_found(
        self,
        artifact_repository: ArtifactRepository,
    ) -> None:
        with pytest.raises(ArtifactRevisionNotFoundError):
            await artifact_repository.mark_artifact_revision_pulling(
                ArtifactRevisionID(uuid.uuid4())
            )

    async def test_update_artifact_revision_bytesize(
        self,
        artifact_repository: ArtifactRepository,
        revision_ops: OpsRepository[ArtifactRevisionData],
        sample_revision_id: uuid.UUID,
    ) -> None:
        """Test updating artifact revision byte size"""
        new_size = 2048000

        updated_revision_id = await artifact_repository.update_artifact_revision_bytesize(
            sample_revision_id, new_size
        )

        assert updated_revision_id == sample_revision_id

        # Verify size was updated
        revision = await revision_ops.get_field(
            ArtifactRevisionQuerier(revision_id=ArtifactRevisionID(sample_revision_id))
        )
        assert revision.size == new_size

    async def test_update_artifact_revision_digest(
        self,
        artifact_repository: ArtifactRepository,
        revision_ops: OpsRepository[ArtifactRevisionData],
        sample_revision_id: uuid.UUID,
    ) -> None:
        """Test updating artifact revision digest"""
        new_digest = "abc123def456"

        updated_revision_id = await artifact_repository.update_artifact_revision_digest(
            sample_revision_id, new_digest
        )

        assert updated_revision_id == sample_revision_id

        # Verify digest was updated
        revision = await revision_ops.get_field(
            ArtifactRevisionQuerier(revision_id=ArtifactRevisionID(sample_revision_id))
        )
        assert revision.digest == new_digest

    async def test_update_artifact_revision_readme(
        self,
        artifact_repository: ArtifactRepository,
        sample_revision_id: uuid.UUID,
    ) -> None:
        """Test updating artifact revision readme"""
        new_readme = "# Updated Readme\n\nThis is updated content."

        updated_revision_id = await artifact_repository.update_artifact_revision_readme(
            sample_revision_id, new_readme
        )

        assert updated_revision_id == sample_revision_id

        # Verify readme was updated
        readme = await artifact_repository.get_artifact_revision_readme(sample_revision_id)
        assert readme == new_readme

    # =========================================================================
    # Tests - Approve/Reject/Reset
    # =========================================================================

    async def test_approve_artifact_revision(
        self,
        artifact_repository: ArtifactRepository,
        sample_artifact_id: uuid.UUID,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> None:
        """Test approving artifact revision (changing status to AVAILABLE)"""
        # First create a revision with NEEDS_APPROVAL status
        revision_id = uuid.uuid4()
        now = datetime.now(UTC)

        async with db_with_cleanup.begin_session() as db_sess:
            revision = ArtifactRevisionRow(
                id=revision_id,
                artifact_id=sample_artifact_id,
                version="v1.0",
                readme="# Test model",
                size=512000,
                status=ArtifactStatus.NEEDS_APPROVAL.value,
                created_at=now,
                updated_at=now,
            )
            db_sess.add(revision)
            await db_sess.flush()

        # Approve the artifact
        approved_revision = await artifact_repository.approve_artifact(revision_id)

        assert approved_revision.status == ArtifactStatus.AVAILABLE

    async def test_reject_artifact_revision(
        self,
        artifact_repository: ArtifactRepository,
        sample_artifact_id: uuid.UUID,
        db_with_cleanup: ExtendedAsyncSAEngine,
    ) -> None:
        """Test rejecting artifact revision (changing status to REJECTED)"""
        # First create a revision with NEEDS_APPROVAL status
        revision_id = uuid.uuid4()
        now = datetime.now(UTC)

        async with db_with_cleanup.begin_session() as db_sess:
            revision = ArtifactRevisionRow(
                id=revision_id,
                artifact_id=sample_artifact_id,
                version="v2.0",
                readme="# Test model",
                size=512000,
                status=ArtifactStatus.NEEDS_APPROVAL.value,
                created_at=now,
                updated_at=now,
            )
            db_sess.add(revision)
            await db_sess.flush()

        # Reject the artifact
        rejected_revision = await artifact_repository.reject_artifact(revision_id)

        assert rejected_revision.status == ArtifactStatus.REJECTED

    @pytest.mark.parametrize("status", [ArtifactStatus.PULLING, ArtifactStatus.VERIFYING])
    async def test_reject_artifact_revision_being_imported(
        self,
        artifact_repository: ArtifactRepository,
        revision_ops: OpsRepository[ArtifactRevisionData],
        sample_revision_id: uuid.UUID,
        status: ArtifactStatus,
    ) -> None:
        """A revision being imported cannot be rejected and keeps its status"""
        await artifact_repository.update_artifact_revision_status(sample_revision_id, status)

        with pytest.raises(ArtifactRevisionImportInProgressError):
            await artifact_repository.reject_artifact(sample_revision_id)

        revision = await revision_ops.get_field(
            ArtifactRevisionQuerier(revision_id=ArtifactRevisionID(sample_revision_id))
        )
        assert revision.status == status

    async def test_reject_available_artifact_revision(
        self,
        artifact_repository: ArtifactRepository,
        sample_revision_id: uuid.UUID,
    ) -> None:
        """An approved revision can still be rejected"""
        await artifact_repository.update_artifact_revision_status(
            sample_revision_id, ArtifactStatus.AVAILABLE
        )

        rejected_revision = await artifact_repository.reject_artifact(sample_revision_id)

        assert rejected_revision.status == ArtifactStatus.REJECTED

    @pytest.mark.parametrize("status", [ArtifactStatus.PULLING, ArtifactStatus.VERIFYING])
    async def test_cancel_running_import(
        self,
        artifact_repository: ArtifactRepository,
        revision_ops: OpsRepository[ArtifactRevisionData],
        sample_revision_id: uuid.UUID,
        status: ArtifactStatus,
    ) -> None:
        """A revision being imported goes back to SCANNED"""
        await artifact_repository.update_artifact_revision_status(sample_revision_id, status)

        await artifact_repository.cancel_artifact_revision_import(sample_revision_id)

        revision = await revision_ops.get_field(
            ArtifactRevisionQuerier(revision_id=ArtifactRevisionID(sample_revision_id))
        )
        assert revision.status == ArtifactStatus.SCANNED

    @pytest.mark.parametrize(
        "status",
        [
            ArtifactStatus.SCANNED,
            ArtifactStatus.NEEDS_APPROVAL,
            ArtifactStatus.AVAILABLE,
            ArtifactStatus.FAILED,
            ArtifactStatus.REJECTED,
        ],
    )
    async def test_cancel_without_running_import(
        self,
        artifact_repository: ArtifactRepository,
        revision_ops: OpsRepository[ArtifactRevisionData],
        sample_revision_id: uuid.UUID,
        status: ArtifactStatus,
    ) -> None:
        """A revision that is not being imported keeps its status"""
        await artifact_repository.update_artifact_revision_status(sample_revision_id, status)

        await artifact_repository.cancel_artifact_revision_import(sample_revision_id)

        revision = await revision_ops.get_field(
            ArtifactRevisionQuerier(revision_id=ArtifactRevisionID(sample_revision_id))
        )
        assert revision.status == status

    async def test_reset_artifact_revision_status(
        self,
        artifact_repository: ArtifactRepository,
        revision_ops: OpsRepository[ArtifactRevisionData],
        sample_revision_id: uuid.UUID,
    ) -> None:
        """Test resetting artifact revision status to SCANNED"""
        # First change status to something other than SCANNED
        await artifact_repository.update_artifact_revision_status(
            sample_revision_id, ArtifactStatus.PULLING
        )

        # Reset the status
        reset_revision_id = await artifact_repository.reset_artifact_revision_status(
            sample_revision_id
        )

        assert reset_revision_id == sample_revision_id

        # Verify status was reset to SCANNED
        revision = await revision_ops.get_field(
            ArtifactRevisionQuerier(revision_id=ArtifactRevisionID(sample_revision_id))
        )
        assert revision.status == ArtifactStatus.SCANNED

    async def test_huggingface_rescan_keeps_the_verification_result(
        self,
        db_with_cleanup: ExtendedAsyncSAEngine,
        artifact_repository: ArtifactRepository,
        test_registry_id: uuid.UUID,
        sample_revision_id: uuid.UUID,
    ) -> None:
        """A scan does not change the stored files, so what was verified still holds"""
        verification_result = VerificationStepResult(
            verifiers={
                "clamav": VerifierResult(
                    success=True,
                    infected_count=0,
                    scanned_at=datetime.now(UTC),
                    scan_time=1.0,
                    scanned_count=3,
                    metadata={},
                )
            }
        )
        async with db_with_cleanup.begin_session() as db_sess:
            await db_sess.execute(
                sa
                .update(ArtifactRevisionRow)
                .where(ArtifactRevisionRow.id == sample_revision_id)
                .values(
                    digest="abc123",
                    verification_result=verification_result.model_dump(mode="json"),
                )
            )

        [artifact] = await artifact_repository.upsert_huggingface_model_artifacts(
            [
                ModelData(
                    id="microsoft/DialoGPT-medium",
                    name="DialoGPT-medium",
                    author=None,
                    revision="main",
                    tags=[],
                    created_at=None,
                    modified_at=None,
                    size=None,
                    readme="# Updated",
                    extra=None,
                    sha=None,
                )
            ],
            test_registry_id,
        )

        [revision] = artifact.revisions
        assert revision.id == sample_revision_id
        assert revision.readme == "# Updated"
        assert revision.digest == "abc123"
        assert revision.verification_result == verification_result

    async def test_get_artifact_revision_readme(
        self,
        artifact_repository: ArtifactRepository,
        sample_revision_id: uuid.UUID,
    ) -> None:
        """Test getting artifact revision readme"""
        readme = await artifact_repository.get_artifact_revision_readme(sample_revision_id)

        assert readme is not None
        assert "DialoGPT-medium" in readme
