"""Fair Share Service."""

from __future__ import annotations

from decimal import Decimal

from ai.backend.manager.data.fair_share.types import (
    FairShareSpec,
)
from ai.backend.manager.data.resource_group.types import FairShareResourceGroupSpec
from ai.backend.manager.models.fair_share.upserters import (
    DomainFairShareUpserter,
    ProjectFairShareUpserter,
    UserFairShareUpserter,
)
from ai.backend.manager.repositories.base.querier import (
    BatchQuerier,
)
from ai.backend.manager.repositories.fair_share.repository import FairShareRepository
from ai.backend.manager.types import TriState

from .actions import (
    BulkUpsertDomainFairShareWeightAction,
    BulkUpsertDomainFairShareWeightActionResult,
    BulkUpsertProjectFairShareWeightAction,
    BulkUpsertProjectFairShareWeightActionResult,
    BulkUpsertUserFairShareWeightAction,
    BulkUpsertUserFairShareWeightActionResult,
    GetDomainFairShareAction,
    GetDomainFairShareActionResult,
    GetProjectFairShareAction,
    GetProjectFairShareActionResult,
    GetUserFairShareAction,
    GetUserFairShareActionResult,
    GlobalSearchDomainFairSharesAction,
    GlobalSearchDomainFairSharesActionResult,
    GlobalSearchProjectFairSharesAction,
    GlobalSearchProjectFairSharesActionResult,
    GlobalSearchUserFairSharesAction,
    GlobalSearchUserFairSharesActionResult,
    SearchRGDomainFairSharesAction,
    SearchRGDomainFairSharesActionResult,
    SearchRGProjectFairSharesAction,
    SearchRGProjectFairSharesActionResult,
    SearchRGUserFairSharesAction,
    SearchRGUserFairSharesActionResult,
    UpsertDomainFairShareWeightAction,
    UpsertDomainFairShareWeightActionResult,
    UpsertProjectFairShareWeightAction,
    UpsertProjectFairShareWeightActionResult,
    UpsertUserFairShareWeightAction,
    UpsertUserFairShareWeightActionResult,
)

__all__ = ("FairShareService",)


class FairShareService:
    """Service for fair share data operations.

    Provides read operations wrapping the FairShareRepository.
    Write operations (upsert) are handled directly by sokovan using the repository.
    """

    _repository: FairShareRepository

    def __init__(self, repository: FairShareRepository) -> None:
        self._repository = repository

    def _weight_state(self, weight: Decimal | None) -> TriState[Decimal]:
        """A bulk weight of ``None`` means the resource group's default, which the row
        records as NULL."""
        if weight is None:
            return TriState[Decimal].nullify()
        return TriState[Decimal].update(weight)

    # Helper methods for creating default fair share data

    def _create_default_spec(
        self, resource_group_spec: FairShareResourceGroupSpec
    ) -> FairShareSpec:
        """Create default FairShareSpec from scaling group spec."""
        return FairShareSpec(
            weight=resource_group_spec.default_weight,
            half_life_days=resource_group_spec.half_life_days,
            lookback_days=resource_group_spec.lookback_days,
            decay_unit_days=resource_group_spec.decay_unit_days,
            resource_weights=resource_group_spec.resource_weights,
        )

    # Domain Fair Share

    async def get_domain_fair_share(
        self, action: GetDomainFairShareAction
    ) -> GetDomainFairShareActionResult:
        """Get a domain fair share record.

        Returns default values if the domain exists but has no fair share record.
        Repository handles default value creation internally.
        """
        result = await self._repository.get_domain_fair_share(
            resource_group_id=action.resource_group_id,
            domain_name=action.domain_name,
        )
        return GetDomainFairShareActionResult(data=result)

    async def search_domain_fair_shares(
        self, action: GlobalSearchDomainFairSharesAction
    ) -> GlobalSearchDomainFairSharesActionResult:
        """Search domain fair shares with pagination."""
        querier = BatchQuerier(
            pagination=action.pagination,
            conditions=action.conditions,
            orders=action.orders,
        )
        result = await self._repository.search_domain_fair_shares(querier)
        return GlobalSearchDomainFairSharesActionResult(
            items=result.items,
            total_count=result.total_count,
            has_next_page=result.has_next_page,
            has_previous_page=result.has_previous_page,
        )

    async def search_rg_domain_fair_shares(
        self,
        action: SearchRGDomainFairSharesAction,
    ) -> SearchRGDomainFairSharesActionResult:
        """Search domain fair shares within a resource group scope.

        Returns all domains in the resource group with complete fair share data.
        Repository fills defaults for entities without records.
        """
        result = await self._repository.search_rg_domain_fair_shares(action.scope, action.querier)

        return SearchRGDomainFairSharesActionResult(
            items=result.items,
            total_count=result.total_count,
            has_next_page=result.has_next_page,
            has_previous_page=result.has_previous_page,
        )

    # Project Fair Share

    async def get_project_fair_share(
        self, action: GetProjectFairShareAction
    ) -> GetProjectFairShareActionResult:
        """Get a project fair share record.

        Returns default values if the project exists but has no fair share record.
        Repository handles default value creation internally.
        """
        result = await self._repository.get_project_fair_share(
            resource_group_id=action.resource_group_id,
            project_id=action.project_id,
        )
        return GetProjectFairShareActionResult(data=result)

    async def search_project_fair_shares(
        self, action: GlobalSearchProjectFairSharesAction
    ) -> GlobalSearchProjectFairSharesActionResult:
        """Search project fair shares with pagination."""
        querier = BatchQuerier(
            pagination=action.pagination,
            conditions=action.conditions,
            orders=action.orders,
        )
        result = await self._repository.search_project_fair_shares(querier)
        return GlobalSearchProjectFairSharesActionResult(
            items=result.items,
            total_count=result.total_count,
            has_next_page=result.has_next_page,
            has_previous_page=result.has_previous_page,
        )

    async def search_rg_project_fair_shares(
        self,
        action: SearchRGProjectFairSharesAction,
    ) -> SearchRGProjectFairSharesActionResult:
        """Search project fair shares within a resource group scope.

        Returns all projects in the resource group with complete fair share data.
        Repository fills defaults for entities without records.
        """
        result = await self._repository.search_rg_project_fair_shares(action.scope, action.querier)

        return SearchRGProjectFairSharesActionResult(
            items=result.items,
            total_count=result.total_count,
            has_next_page=result.has_next_page,
            has_previous_page=result.has_previous_page,
        )

    # User Fair Share

    async def get_user_fair_share(
        self, action: GetUserFairShareAction
    ) -> GetUserFairShareActionResult:
        """Get a user fair share record.

        Returns default values if the user exists in the project but has no fair share record.
        Repository handles default value creation internally.
        """
        result = await self._repository.get_user_fair_share(
            resource_group_id=action.resource_group_id,
            project_id=action.project_id,
            user_uuid=action.user_uuid,
        )
        return GetUserFairShareActionResult(data=result)

    async def search_user_fair_shares(
        self, action: GlobalSearchUserFairSharesAction
    ) -> GlobalSearchUserFairSharesActionResult:
        """Search user fair shares with pagination."""
        querier = BatchQuerier(
            pagination=action.pagination,
            conditions=action.conditions,
            orders=action.orders,
        )
        result = await self._repository.search_user_fair_shares(querier)
        return GlobalSearchUserFairSharesActionResult(
            items=result.items,
            total_count=result.total_count,
            has_next_page=result.has_next_page,
            has_previous_page=result.has_previous_page,
        )

    async def search_rg_user_fair_shares(
        self,
        action: SearchRGUserFairSharesAction,
    ) -> SearchRGUserFairSharesActionResult:
        """Search user fair shares within a resource group scope.

        Returns all users in the resource group with complete fair share data.
        Repository fills defaults for entities without records.
        """
        result = await self._repository.search_rg_user_fair_shares(action.scope, action.querier)

        return SearchRGUserFairSharesActionResult(
            items=result.items,
            total_count=result.total_count,
            has_next_page=result.has_next_page,
            has_previous_page=result.has_previous_page,
        )

    # Upsert Weight Operations

    async def upsert_domain_fair_share_weight(
        self, action: UpsertDomainFairShareWeightAction
    ) -> UpsertDomainFairShareWeightActionResult:
        """Upsert a domain fair share weight."""
        upserter = DomainFairShareUpserter(
            resource_group=action.resource_group,
            resource_group_id=action.resource_group_id,
            domain_name=action.domain_name,
            weight=TriState.from_graphql(action.weight),
        )
        result = await self._repository.upsert_domain_fair_share(upserter)
        return UpsertDomainFairShareWeightActionResult(data=result)

    async def upsert_project_fair_share_weight(
        self, action: UpsertProjectFairShareWeightAction
    ) -> UpsertProjectFairShareWeightActionResult:
        """Upsert a project fair share weight."""
        upserter = ProjectFairShareUpserter(
            resource_group=action.resource_group,
            resource_group_id=action.resource_group_id,
            project_id=action.project_id,
            domain_name=action.domain_name,
            weight=TriState.from_graphql(action.weight),
        )
        result = await self._repository.upsert_project_fair_share(upserter)
        return UpsertProjectFairShareWeightActionResult(data=result)

    async def upsert_user_fair_share_weight(
        self, action: UpsertUserFairShareWeightAction
    ) -> UpsertUserFairShareWeightActionResult:
        """Upsert a user fair share weight."""
        upserter = UserFairShareUpserter(
            resource_group=action.resource_group,
            resource_group_id=action.resource_group_id,
            user_uuid=action.user_uuid,
            project_id=action.project_id,
            domain_name=action.domain_name,
            weight=TriState.from_graphql(action.weight),
        )
        result = await self._repository.upsert_user_fair_share(upserter)
        return UpsertUserFairShareWeightActionResult(data=result)

    # Bulk Upsert Weight Methods

    async def bulk_upsert_domain_fair_share_weight(
        self, action: BulkUpsertDomainFairShareWeightAction
    ) -> BulkUpsertDomainFairShareWeightActionResult:
        """Bulk upsert domain fair share weights."""
        if not action.inputs:
            return BulkUpsertDomainFairShareWeightActionResult(upserted_count=0)

        upserters = [
            DomainFairShareUpserter(
                resource_group=action.resource_group,
                resource_group_id=action.resource_group_id,
                domain_name=input_item.domain_name,
                weight=self._weight_state(input_item.weight),
            )
            for input_item in action.inputs
        ]
        result = await self._repository.bulk_upsert_domain_fair_share(upserters)
        return BulkUpsertDomainFairShareWeightActionResult(upserted_count=len(result))

    async def bulk_upsert_project_fair_share_weight(
        self, action: BulkUpsertProjectFairShareWeightAction
    ) -> BulkUpsertProjectFairShareWeightActionResult:
        """Bulk upsert project fair share weights."""
        if not action.inputs:
            return BulkUpsertProjectFairShareWeightActionResult(upserted_count=0)

        upserters = [
            ProjectFairShareUpserter(
                resource_group=action.resource_group,
                resource_group_id=action.resource_group_id,
                project_id=input_item.project_id,
                domain_name=input_item.domain_name,
                weight=self._weight_state(input_item.weight),
            )
            for input_item in action.inputs
        ]
        result = await self._repository.bulk_upsert_project_fair_share(upserters)
        return BulkUpsertProjectFairShareWeightActionResult(upserted_count=len(result))

    async def bulk_upsert_user_fair_share_weight(
        self, action: BulkUpsertUserFairShareWeightAction
    ) -> BulkUpsertUserFairShareWeightActionResult:
        """Bulk upsert user fair share weights."""
        if not action.inputs:
            return BulkUpsertUserFairShareWeightActionResult(upserted_count=0)

        upserters = [
            UserFairShareUpserter(
                resource_group=action.resource_group,
                resource_group_id=action.resource_group_id,
                user_uuid=input_item.user_uuid,
                project_id=input_item.project_id,
                domain_name=input_item.domain_name,
                weight=self._weight_state(input_item.weight),
            )
            for input_item in action.inputs
        ]
        result = await self._repository.bulk_upsert_user_fair_share(upserters)
        return BulkUpsertUserFairShareWeightActionResult(upserted_count=len(result))
