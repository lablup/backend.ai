from __future__ import annotations

import logging
from collections.abc import Collection, Mapping
from datetime import datetime, timedelta
from decimal import Decimal
from typing import Any
from uuid import UUID

import msgpack
from dateutil.tz import tzutc

from ai.backend.common.clients.valkey_client.valkey_stat.client import ValkeyStatClient
from ai.backend.common.exception import BackendAIError
from ai.backend.common.identifier.project import ProjectID
from ai.backend.common.identifier.user import UserID
from ai.backend.common.metrics.metric import DomainType, LayerType
from ai.backend.common.resilience.policies.metrics import MetricArgs, MetricPolicy
from ai.backend.common.resilience.policies.retry import BackoffStrategy, RetryArgs, RetryPolicy
from ai.backend.common.resilience.resilience import Resilience
from ai.backend.common.types import AccessKey, SlotName, SSHPublicKey
from ai.backend.common.utils import nmget
from ai.backend.logging.utils import BraceStyleAdapter
from ai.backend.manager.data.common.types import SearchResult
from ai.backend.manager.data.keypair.types import GeneratedKeyPairData, KeyPairCreator, KeyPairData
from ai.backend.manager.data.user.types import (
    BulkUserCreateResultData,
    BulkUserUpdateResultData,
    UserCreateResultData,
    UserData,
    UserSearchResult,
)
from ai.backend.manager.models.keypair.row import KeyPairRow
from ai.backend.manager.models.session import SessionRow
from ai.backend.manager.models.storage import StorageSessionManager
from ai.backend.manager.models.user import UserRow
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.manager.repositories.base.creator import Creator
from ai.backend.manager.repositories.base.querier import BatchQuerier
from ai.backend.manager.repositories.base.updater import Updater
from ai.backend.manager.repositories.keypair.types import (
    KeypairResourcePolicyKeypairSearchScope,
    UserKeypairSearchScope,
)
from ai.backend.manager.repositories.user.db_source import UserDBSource
from ai.backend.manager.repositories.user.types import (
    DomainUserSearchScope,
    ProjectUserSearchScope,
    RoleUserSearchScope,
)
from ai.backend.manager.services.user.types import UserCreateSpec, UserUpdateSpec

log = BraceStyleAdapter(logging.getLogger(__spec__.name))


user_repository_resilience = Resilience(
    policies=[
        MetricPolicy(MetricArgs(domain=DomainType.REPOSITORY, layer=LayerType.USER_REPOSITORY)),
        RetryPolicy(
            RetryArgs(
                max_retries=10,
                retry_delay=0.1,
                backoff_strategy=BackoffStrategy.FIXED,
                non_retryable_exceptions=(BackendAIError,),
            )
        ),
    ]
)


class UserRepository:
    _db_source: UserDBSource

    def __init__(self, db: ExtendedAsyncSAEngine) -> None:
        self._db_source = UserDBSource(db)

    @user_repository_resilience.apply()
    async def get_user_by_uuid(self, user_uuid: UUID) -> UserData:
        """
        Get user by UUID without ownership validation.
        Admin-only operation.
        """
        return await self._db_source.get_user_by_uuid(user_uuid)

    @user_repository_resilience.apply()
    async def get_by_email_validated(
        self,
        email: str,
    ) -> UserData:
        """
        Get user by email with ownership validation.
        Returns None if user not found or access denied.
        """
        return await self._db_source.get_by_email_validated(email)

    @user_repository_resilience.apply()
    async def create_user_validated(
        self, creator: Creator[UserRow], group_ids: list[str] | None
    ) -> UserCreateResultData:
        """
        Create a new user with default keypair and group associations.
        """
        return await self._db_source.create_user_validated(creator, group_ids)

    @user_repository_resilience.apply()
    async def assign_project_membership(self, user_uuid: UUID, project_id: ProjectID) -> None:
        """Add a user to a project, mapping the user to the project's member role."""
        await self._db_source.assign_project_membership(user_uuid, project_id)

    @user_repository_resilience.apply()
    async def assign_users_to_scope(
        self, user_uuid: UserID, domain_name: str | None, project_ids: Collection[ProjectID]
    ) -> None:
        """Grant the auto_assign roles of a new user's initial domain/project scopes."""
        await self._db_source.assign_users_to_scope(user_uuid, domain_name, project_ids)

    @user_repository_resilience.apply()
    async def assign_user_to_model_store(self, user_uuid: UserID, domain_name: str | None) -> None:
        """Add a user to its domain's model-store project and grant its auto_assign roles."""
        await self._db_source.assign_user_to_model_store(user_uuid, domain_name)

    @user_repository_resilience.apply()
    async def bulk_create_users_validated(
        self,
        items: list[UserCreateSpec],
    ) -> BulkUserCreateResultData:
        """
        Create multiple users with partial failure support.
        """
        return await self._db_source.bulk_create_users_validated(items)

    @user_repository_resilience.apply()
    async def update_user_validated(
        self,
        email: str,
        updater: Updater[UserRow],
    ) -> UserData:
        """
        Update user with ownership validation and handle role/group changes.
        """
        return await self._db_source.update_user_validated(email, updater)

    @user_repository_resilience.apply()
    async def bulk_update_users_validated(
        self,
        items: list[UserUpdateSpec],
    ) -> BulkUserUpdateResultData:
        """
        Update multiple users with partial failure support.
        """
        return await self._db_source.bulk_update_users_validated(items)

    @user_repository_resilience.apply()
    async def update_user_by_uuid_validated(
        self,
        user_uuid: UUID,
        updater: Updater[UserRow],
    ) -> UserData:
        """Update user by UUID with validation and handle role/group changes."""
        return await self._db_source.update_user_by_uuid_validated(user_uuid, updater)

    @user_repository_resilience.apply()
    async def delete_user_by_uuid_validated(self, user_uuid: UUID) -> None:
        """Soft delete user by UUID, setting status to DELETED and deactivating keypairs."""
        await self._db_source.delete_user_by_uuid_validated(user_uuid)

    @user_repository_resilience.apply()
<<<<<<< HEAD
    async def soft_delete_user_validated(self, email: str) -> None:
        """
        Soft delete user by setting status to DELETED and deactivating keypairs.
        """
        await self._db_source.soft_delete_user_validated(email)

    @user_repository_resilience.apply()
    async def purge_user(self, email: str) -> None:
        """Completely purge user and all associated data."""
        await self._db_source.purge_user(email)
=======
    async def bulk_delete_users_by_uuid_validated(self, user_uuids: list[UUID]) -> list[UserData]:
        """Soft delete users in one transaction; none is deleted if any one cannot be."""
        return await self._db_source.bulk_delete_users_by_uuid_validated(user_uuids)

    @user_repository_resilience.apply()
    async def restore_user_by_uuid_validated(self, user_uuid: UUID) -> None:
        """Restore a soft-deleted user by UUID, setting status back to ACTIVE."""
        await self._db_source.restore_user_by_uuid_validated(user_uuid)
>>>>>>> fe5e46352 (fix(BAI-1530): make bulk user delete atomic, check self allowed IP lockout, fill bulk purge successes (#17425))

    @user_repository_resilience.apply()
    async def purge_user_by_uuid(self, user_uuid: UUID) -> None:
        """Completely purge user and all associated data by UUID."""
        await self._db_source.purge_user_by_uuid(user_uuid)

    @user_repository_resilience.apply()
    async def check_user_vfolder_mounted_to_active_kernels(self, user_uuid: UUID) -> bool:
        """Check if user's vfolders are mounted to active kernels."""
        return await self._db_source.check_user_vfolder_mounted_to_active_kernels(user_uuid)

    @user_repository_resilience.apply()
    async def migrate_shared_vfolders(
        self,
        deleted_user_uuid: UUID,
        target_user_uuid: UUID,
        target_user_email: str,
    ) -> int:
        """Migrate shared virtual folders ownership to target user."""
        return await self._db_source.migrate_shared_vfolders(
            deleted_user_uuid, target_user_uuid, target_user_email
        )

    @user_repository_resilience.apply()
    async def retrieve_active_sessions(self, user_uuid: UUID) -> list[SessionRow]:
        """Retrieve active sessions for a user."""
        return await self._db_source.retrieve_active_sessions(user_uuid)

    @user_repository_resilience.apply()
    async def delegate_endpoint_ownership(
        self,
        user_uuid: UUID,
        target_user_uuid: UUID,
        target_main_access_key: AccessKey,
    ) -> None:
        """Delegate endpoint ownership to another user."""
        await self._db_source.delegate_endpoint_ownership(
            user_uuid, target_user_uuid, target_main_access_key
        )

    @user_repository_resilience.apply()
    async def delete_endpoints(
        self,
        user_uuid: UUID,
        delete_destroyed_only: bool = False,
    ) -> None:
        """Delete user's endpoints."""
        await self._db_source.delete_endpoints(user_uuid, delete_destroyed_only)

    @user_repository_resilience.apply()
    async def get_user_time_binned_monthly_stats(
        self,
        user_uuid: UUID,
        valkey_stat_client: ValkeyStatClient,
    ) -> list[dict[str, Any]]:
        """
        Generate time-binned (15 min) stats for the last one month for a specific user.
        """
        return await self._get_time_binned_monthly_stats(user_uuid, valkey_stat_client)

    @user_repository_resilience.apply()
    async def get_admin_time_binned_monthly_stats(
        self,
        valkey_stat_client: ValkeyStatClient,
    ) -> list[dict[str, Any]]:
        """Get time-binned monthly statistics for all users."""
        return await self._get_time_binned_monthly_stats(None, valkey_stat_client)

    @user_repository_resilience.apply()
    async def delete_user_vfolders(
        self,
        user_uuid: UUID,
        storage_manager: StorageSessionManager,
    ) -> int:
        """Delete user's all virtual folders and their physical data."""
        return await self._db_source.delete_vfolders(user_uuid, storage_manager)

    @user_repository_resilience.apply()
    async def delete_user_keypairs_with_valkey(
        self,
        user_uuid: UUID,
        valkey_stat_client: ValkeyStatClient,
    ) -> int:
        """Delete user's keypairs including Valkey concurrency cleanup."""
        return await self._db_source.delete_keypairs_with_valkey(user_uuid, valkey_stat_client)

    @user_repository_resilience.apply()
    async def search_users(self, querier: BatchQuerier) -> UserSearchResult:
        """Search all users with pagination and filters (admin only).

        Args:
            querier: BatchQuerier containing conditions, orders, and pagination.

        Returns:
            UserSearchResult with matching users and pagination info.
        """
        return await self._db_source.search_users(querier=querier)

    @user_repository_resilience.apply()
    async def search_users_by_domain(
        self, scope: DomainUserSearchScope, querier: BatchQuerier
    ) -> UserSearchResult:
        """Search users within a domain.

        Args:
            scope: DomainUserSearchScope defining the domain to search within.
            querier: BatchQuerier containing conditions, orders, and pagination.

        Returns:
            UserSearchResult with matching users and pagination info.
        """
        return await self._db_source.search_users_by_domain(scope, querier)

    @user_repository_resilience.apply()
    async def search_users_by_project(
        self, scope: ProjectUserSearchScope, querier: BatchQuerier
    ) -> UserSearchResult:
        """Search users within a project.

        Args:
            scope: ProjectUserSearchScope defining the project to search within.
            querier: BatchQuerier containing conditions, orders, and pagination.

        Returns:
            UserSearchResult with matching users and pagination info.
        """
        return await self._db_source.search_users_by_project(scope, querier)

    @user_repository_resilience.apply()
    async def search_users_by_role(
        self, scope: RoleUserSearchScope, querier: BatchQuerier
    ) -> UserSearchResult:
        """Search users assigned to a role."""
        return await self._db_source.search_users_by_role(scope, querier)

    @user_repository_resilience.apply()
    async def issue_my_keypair(self, user_uuid: UUID) -> GeneratedKeyPairData:
        """Issue a new keypair for the current user."""
        return await self._db_source.issue_my_keypair(user_uuid)

    @user_repository_resilience.apply()
    async def revoke_my_keypair(self, user_uuid: UUID, access_key: str) -> None:
        """Revoke a keypair owned by the current user."""
        await self._db_source.revoke_my_keypair(user_uuid, access_key)

    @user_repository_resilience.apply()
    async def update_my_keypair(self, user_uuid: UUID, updater: Updater[KeyPairRow]) -> KeyPairData:
        """Update a keypair owned by the current user."""
        return await self._db_source.update_my_keypair(user_uuid, updater)

    @user_repository_resilience.apply()
    async def switch_my_main_access_key(self, user_uuid: UUID, access_key: str) -> None:
        """Switch the main access key for the current user."""
        await self._db_source.switch_my_main_access_key(user_uuid, access_key)

    @user_repository_resilience.apply()
    async def search_my_keypairs(
        self,
        scope: UserKeypairSearchScope,
        querier: BatchQuerier,
    ) -> SearchResult[KeyPairData]:
        """Search keypairs owned by the scoped user.

        Args:
            scope: Search scope containing the user UUID whose keypairs to retrieve.
            querier: BatchQuerier containing conditions, orders, and pagination.

        Returns:
            SearchResult with matching keypairs and pagination info.
        """
        return await self._db_source.search_my_keypairs(scope, querier)

    @user_repository_resilience.apply()
    async def search_keypairs_by_resource_policy(
        self,
        scope: KeypairResourcePolicyKeypairSearchScope,
        querier: BatchQuerier,
    ) -> SearchResult[KeyPairData]:
        """Search keypairs assigned to a keypair resource policy.

        Args:
            scope: Search scope containing the resource policy name to filter by.
            querier: BatchQuerier containing conditions, orders, and pagination.

        Returns:
            SearchResult with matching keypairs and pagination info.
        """
        return await self._db_source.search_keypairs_by_resource_policy(scope, querier)

    # ------------------------------------------------------------------ admin keypair operations

    @user_repository_resilience.apply()
    async def admin_create_keypair(
        self, user_id: UUID, creator: KeyPairCreator
    ) -> GeneratedKeyPairData:
        """Admin creates a keypair for a given user."""
        return await self._db_source.admin_create_keypair(user_id, creator)

    @user_repository_resilience.apply()
    async def admin_update_keypair(self, updater: Updater[KeyPairRow]) -> KeyPairData:
        """Admin updates any keypair by access key."""
        return await self._db_source.admin_update_keypair(updater)

    @user_repository_resilience.apply()
    async def admin_delete_keypair(self, access_key: str) -> None:
        """Admin deletes any keypair by access key."""
        await self._db_source.admin_delete_keypair(access_key)

    @user_repository_resilience.apply()
    async def admin_search_keypairs(
        self,
        querier: BatchQuerier,
    ) -> SearchResult[KeyPairData]:
        """Admin search all keypairs without scope restriction."""
        return await self._db_source.admin_search_keypairs(querier)

    @user_repository_resilience.apply()
    async def admin_get_keypair(self, access_key: str) -> KeyPairData:
        """Admin retrieves a single keypair by access key."""
        return await self._db_source.admin_get_keypair(access_key)

    @user_repository_resilience.apply()
    async def admin_update_ssh_public_key(
        self,
        access_key: AccessKey,
        ssh_public_key: SSHPublicKey,
    ) -> None:
        """Admin registers (overwrites) a user's SSH public key."""
        await self._db_source.admin_update_ssh_public_key(
            access_key=access_key,
            ssh_public_key=ssh_public_key,
        )

    @user_repository_resilience.apply()
    async def admin_clear_ssh_keypair(self, access_key: str) -> None:
        """Admin clears a user's SSH keypair."""
        await self._db_source.admin_clear_ssh_keypair(access_key=access_key)

    @user_repository_resilience.apply()
    async def admin_get_ssh_public_key(self, access_key: str) -> str | None:
        """Admin retrieves a user's SSH public key (never the private key)."""
        return await self._db_source.admin_get_ssh_public_key(access_key=access_key)

    async def _get_time_binned_monthly_stats(
        self,
        user_uuid: UUID | None,
        valkey_stat_client: ValkeyStatClient,
    ) -> list[dict[str, Any]]:
        """
        Generate time-binned (15 min) stats for the last one month.
        """
        time_window = 900  # 15 min
        stat_length = 2880  # 15 * 4 * 24 * 30
        now = datetime.now(tzutc())
        start_date = now - timedelta(days=30)

        # DB query via db_source
        rows = await self._db_source.get_kernel_rows_for_monthly_stats(user_uuid)

        # Build time-series of time-binned stats.
        start_date_ts = start_date.timestamp()
        time_series_list: list[dict[str, Any]] = [
            {
                "date": start_date_ts + (idx * time_window),
                "num_sessions": {
                    "value": 0,
                    "unit_hint": "count",
                },
                "cpu_allocated": {
                    "value": 0,
                    "unit_hint": "count",
                },
                "mem_allocated": {
                    "value": 0,
                    "unit_hint": "bytes",
                },
                "gpu_allocated": {
                    "value": 0,
                    "unit_hint": "count",
                },
                "io_read_bytes": {
                    "value": 0,
                    "unit_hint": "bytes",
                },
                "io_write_bytes": {
                    "value": 0,
                    "unit_hint": "bytes",
                },
                "disk_used": {
                    "value": 0,
                    "unit_hint": "bytes",
                },
            }
            for idx in range(stat_length)
        ]

        # Valkey batch fetch
        kernel_ids = [str(row.id) for row in rows]
        raw_stats = await valkey_stat_client.get_user_kernel_statistics_batch(kernel_ids)

        for row, raw_stat in zip(rows, raw_stats, strict=True):
            if raw_stat is not None:
                last_stat = msgpack.unpackb(raw_stat)
                io_read_byte = int(nmget(last_stat, "io_read.current", 0))
                io_write_byte = int(nmget(last_stat, "io_write.current", 0))
                disk_used = int(nmget(last_stat, "io_scratch_size.stats.max", 0, "/"))
            else:
                io_read_byte = 0
                io_write_byte = 0
                disk_used = 0

            occupied_slots: Mapping[str, Any] = row.occupied_slots
            kernel_created_at: float = row.created_at.timestamp()
            kernel_terminated_at: float = row.terminated_at.timestamp()
            cpu_value = int(occupied_slots.get("cpu", 0))
            mem_value = int(occupied_slots.get("mem", 0))
            gpu_allocated_value = Decimal(0)
            for key, value in occupied_slots.items():
                if SlotName(key).is_accelerator():
                    gpu_allocated_value += value

            start_index = int((kernel_created_at - start_date_ts) // time_window)
            end_index = int((kernel_terminated_at - start_date_ts) // time_window) + 1
            if start_index < 0:
                start_index = 0
            for time_series in time_series_list[start_index:end_index]:
                time_series["num_sessions"]["value"] += 1
                time_series["cpu_allocated"]["value"] += cpu_value
                time_series["mem_allocated"]["value"] += mem_value
                time_series["gpu_allocated"]["value"] += gpu_allocated_value
                time_series["io_read_bytes"]["value"] += io_read_byte
                time_series["io_write_bytes"]["value"] += io_write_byte
                time_series["disk_used"]["value"] += disk_used

        # Change Decimal type to float to serialize to JSON
        for time_series in time_series_list:
            time_series["gpu_allocated"]["value"] = float(time_series["gpu_allocated"]["value"])
        return time_series_list
