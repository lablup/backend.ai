from typing import cast, override

from ai.backend.manager.actions.monitors.monitor import ActionMonitor
from ai.backend.manager.actions.processor import ActionProcessor
from ai.backend.manager.actions.processor.scope import ScopeActionProcessor
from ai.backend.manager.actions.processor.single_entity import SingleEntityActionProcessor
from ai.backend.manager.actions.types import AbstractProcessorPackage, ActionSpec
from ai.backend.manager.actions.validator.base import ActionValidator
from ai.backend.manager.actions.validator.scope import ScopeActionValidator
from ai.backend.manager.actions.validator.single_entity import SingleEntityActionValidator
from ai.backend.manager.actions.validators import ActionValidators
from ai.backend.manager.actions.validators.rbac import LegacyRBACValidators
from ai.backend.manager.services.user.actions.admin_month_stats import (
    AdminMonthStatsAction,
    AdminMonthStatsActionResult,
)
from ai.backend.manager.services.user.actions.create_user import (
    BulkCreateUserAction,
    BulkCreateUserActionResult,
    CreateUserAction,
    CreateUserActionResult,
)
from ai.backend.manager.services.user.actions.delete_user import (
    BulkDeleteUserAction,
    BulkDeleteUserActionResult,
    DeleteUserAction,
    DeleteUserActionResult,
    DeleteUserByIdAction,
    DeleteUserByIdActionResult,
)
from ai.backend.manager.services.user.actions.get_user import (
    GetUserAction,
    GetUserActionResult,
)
from ai.backend.manager.services.user.actions.keypair_ops import (
    AdminCreateKeypairAction,
    AdminCreateKeypairActionResult,
    AdminDeleteKeypairAction,
    AdminDeleteKeypairActionResult,
    AdminDeleteSSHKeypairAction,
    AdminDeleteSSHKeypairActionResult,
    AdminGetKeypairAction,
    AdminGetKeypairActionResult,
    AdminGetSSHKeypairAction,
    AdminGetSSHKeypairActionResult,
    AdminRegisterSSHKeypairAction,
    AdminRegisterSSHKeypairActionResult,
    AdminSearchKeypairsAction,
    AdminSearchKeypairsActionResult,
    AdminUpdateKeypairAction,
    AdminUpdateKeypairActionResult,
    IssueMyKeypairAction,
    IssueMyKeypairActionResult,
    RevokeMyKeypairAction,
    RevokeMyKeypairActionResult,
    SearchKeypairsByResourcePolicyAction,
    SearchKeypairsByResourcePolicyActionResult,
    SearchMyKeypairsAction,
    SearchMyKeypairsActionResult,
    SwitchMyMainAccessKeyAction,
    SwitchMyMainAccessKeyActionResult,
    UpdateMyKeypairAction,
    UpdateMyKeypairActionResult,
)
from ai.backend.manager.services.user.actions.modify_user import (
    BulkModifyUserAction,
    BulkModifyUserActionResult,
    ModifyUserAction,
    ModifyUserActionResult,
    ModifyUserByIdAction,
    ModifyUserByIdActionResult,
)
from ai.backend.manager.services.user.actions.purge_user import (
    BulkPurgeUserAction,
    BulkPurgeUserActionResult,
    PurgeUserAction,
    PurgeUserActionResult,
    PurgeUserByIdAction,
    PurgeUserByIdActionResult,
)
from ai.backend.manager.services.user.actions.search_users import (
    SearchUsersAction,
    SearchUsersActionResult,
)
from ai.backend.manager.services.user.actions.search_users_by_domain import (
    SearchUsersByDomainAction,
    SearchUsersByDomainActionResult,
)
from ai.backend.manager.services.user.actions.search_users_by_project import (
    SearchUsersByProjectAction,
    SearchUsersByProjectActionResult,
)
from ai.backend.manager.services.user.actions.search_users_by_role import (
    SearchUsersByRoleAction,
    SearchUsersByRoleActionResult,
)
from ai.backend.manager.services.user.actions.user_month_stats import (
    UserMonthStatsAction,
    UserMonthStatsActionResult,
)
from ai.backend.manager.services.user.service import UserService


class UserProcessors(AbstractProcessorPackage):
    # Scope actions with RBAC
    create_user: ScopeActionProcessor[CreateUserAction, CreateUserActionResult]
    search_users_by_domain: ActionProcessor[
        SearchUsersByDomainAction, SearchUsersByDomainActionResult
    ]
    search_users_by_project: ActionProcessor[
        SearchUsersByProjectAction, SearchUsersByProjectActionResult
    ]
    search_users_by_role: ActionProcessor[SearchUsersByRoleAction, SearchUsersByRoleActionResult]
    search_keypairs_by_resource_policy: ScopeActionProcessor[
        SearchKeypairsByResourcePolicyAction, SearchKeypairsByResourcePolicyActionResult
    ]
    # Single entity actions with RBAC
    get_user: SingleEntityActionProcessor[GetUserAction, GetUserActionResult]
<<<<<<< HEAD
    modify_user: SingleEntityActionProcessor[ModifyUserAction, ModifyUserActionResult]
    modify_user_by_id: SingleEntityActionProcessor[ModifyUserByIdAction, ModifyUserByIdActionResult]
    delete_user: ActionProcessor[DeleteUserAction, DeleteUserActionResult]
    delete_user_by_id: SingleEntityActionProcessor[DeleteUserByIdAction, DeleteUserByIdActionResult]
=======
    update_user: SingleEntityActionProcessor[UpdateUserAction, UpdateUserActionResult]
    delete_user: SingleEntityActionProcessor[DeleteUserAction, DeleteUserActionResult]
    bulk_delete_users: GlobalActionProcessor[BulkDeleteUserAction, BulkDeleteUserActionResult]
    restore_user: SingleEntityActionProcessor[RestoreUserAction, RestoreUserActionResult]
>>>>>>> fe5e46352 (fix(BAI-1530): make bulk user delete atomic, check self allowed IP lockout, fill bulk purge successes (#17425))
    purge_user: SingleEntityActionProcessor[PurgeUserAction, PurgeUserActionResult]
    purge_user_by_id: SingleEntityActionProcessor[PurgeUserByIdAction, PurgeUserByIdActionResult]
    # Bulk actions without RBAC (special handling)
    bulk_create_users: ActionProcessor[BulkCreateUserAction, BulkCreateUserActionResult]
    bulk_modify_users: ActionProcessor[BulkModifyUserAction, BulkModifyUserActionResult]
    bulk_purge_users: ActionProcessor[BulkPurgeUserAction, BulkPurgeUserActionResult]
    # Internal/stats actions without RBAC
    user_month_stats: ActionProcessor[UserMonthStatsAction, UserMonthStatsActionResult]
    admin_month_stats: ActionProcessor[AdminMonthStatsAction, AdminMonthStatsActionResult]
    search_users: ActionProcessor[SearchUsersAction, SearchUsersActionResult]
    issue_my_keypair: ActionProcessor[IssueMyKeypairAction, IssueMyKeypairActionResult]
    revoke_my_keypair: ActionProcessor[RevokeMyKeypairAction, RevokeMyKeypairActionResult]
    switch_my_main_access_key: ActionProcessor[
        SwitchMyMainAccessKeyAction, SwitchMyMainAccessKeyActionResult
    ]
    update_my_keypair: ActionProcessor[UpdateMyKeypairAction, UpdateMyKeypairActionResult]
    search_my_keypairs: ActionProcessor[SearchMyKeypairsAction, SearchMyKeypairsActionResult]
    # Admin keypair operations
    admin_create_keypair: ActionProcessor[AdminCreateKeypairAction, AdminCreateKeypairActionResult]
    admin_update_keypair: ActionProcessor[AdminUpdateKeypairAction, AdminUpdateKeypairActionResult]
    admin_delete_keypair: ActionProcessor[AdminDeleteKeypairAction, AdminDeleteKeypairActionResult]
    admin_search_keypairs: ActionProcessor[
        AdminSearchKeypairsAction, AdminSearchKeypairsActionResult
    ]
    admin_get_keypair: ActionProcessor[AdminGetKeypairAction, AdminGetKeypairActionResult]
    # Admin SSH keypair operations
    admin_register_ssh_keypair: ActionProcessor[
        AdminRegisterSSHKeypairAction, AdminRegisterSSHKeypairActionResult
    ]
    admin_delete_ssh_keypair: ActionProcessor[
        AdminDeleteSSHKeypairAction, AdminDeleteSSHKeypairActionResult
    ]
    admin_get_ssh_keypair: ActionProcessor[AdminGetSSHKeypairAction, AdminGetSSHKeypairActionResult]

    def __init__(
        self,
        user_service: UserService,
        action_monitors: list[ActionMonitor],
        validators: ActionValidators,
    ) -> None:
<<<<<<< HEAD
        # Scope actions with RBAC — create_user is also invoked from gql_legacy,
        # so use the non-enforcing legacy validator to avoid breaking callers.
        # Mocked test fixtures do not provide a legacy_rbac, so isinstance
        # guards against MagicMock attribute access returning a truthy mock.
        legacy_rbac = validators.legacy_rbac
        if isinstance(legacy_rbac, LegacyRBACValidators):
            legacy_scope_validator: ScopeActionValidator = legacy_rbac.scope
            legacy_single_entity_validator: SingleEntityActionValidator = legacy_rbac.single_entity
        else:
            legacy_scope_validator = validators.rbac.scope
            legacy_single_entity_validator = validators.rbac.single_entity
        self.create_user = ScopeActionProcessor(
            user_service.create_user,
            action_monitors,
            validators=[legacy_scope_validator],
=======
        self.lookup = group.lookup_ops(LookupUserAction)
        self.bulk_lookup = group.bulk_lookup_ops(BulkLookupUsersAction)
        self.lookup_keypair_owner = group.key_owner_lookup_ops(LookupKeypairOwnerByAccessKeyAction)
        self.bulk_get = group.partial_bulk_get_ops(BulkGetUsersAction)
        self.global_search = group.global_searcher_ops(GlobalSearchUsersAction)
        self.scoped_search = group.scoped_search_ops(ScopedSearchUsersAction)
        self.create_user = group.scope(CreateUserAction, user_service.create_user)
        self.get_user = group.single_entity(GetUserAction, user_service.get_user)
        self.update_user = group.single_entity(UpdateUserAction, user_service.update_user)
        self.delete_user = group.single_entity(DeleteUserAction, user_service.delete_user)
        self.bulk_delete_users = group.global_scope(
            BulkDeleteUserAction, user_service.bulk_delete_users
        )
        self.restore_user = group.single_entity(RestoreUserAction, user_service.restore_user)
        self.purge_user = group.single_entity(PurgeUserAction, user_service.purge_user)
        self.bulk_create_users = group.global_scope(
            BulkCreateUserAction, user_service.bulk_create_users
>>>>>>> fe5e46352 (fix(BAI-1530): make bulk user delete atomic, check self allowed IP lockout, fill bulk purge successes (#17425))
        )
        self.search_users_by_domain = ActionProcessor(
            user_service.search_users_by_domain, action_monitors
        )
        self.search_users_by_project = ActionProcessor(
            user_service.search_users_by_project,
            action_monitors,
            validators=[cast(ActionValidator, validators.rbac.scope)],
        )
        self.search_users_by_role = ActionProcessor(
            user_service.search_users_by_role, action_monitors
        )
        self.search_keypairs_by_resource_policy = ScopeActionProcessor(
            user_service.search_keypairs_by_resource_policy,
            action_monitors,
            validators=[validators.rbac.scope],
        )
        # Single entity actions with RBAC
        self.get_user = SingleEntityActionProcessor(
            user_service.get_user, action_monitors, validators=[validators.rbac.single_entity]
        )
        # modify_user is also invoked from gql_legacy — non-enforcing validator.
        self.modify_user = SingleEntityActionProcessor(
            user_service.modify_user,
            action_monitors,
            validators=[legacy_single_entity_validator],
        )
        self.modify_user_by_id = SingleEntityActionProcessor(
            user_service.modify_user_by_id,
            action_monitors,
            validators=[validators.rbac.single_entity],
        )
        self.delete_user = ActionProcessor(user_service.delete_user, action_monitors)
        self.delete_user_by_id = SingleEntityActionProcessor(
            user_service.delete_user_by_id,
            action_monitors,
            validators=[validators.rbac.single_entity],
        )
        # purge_user is invoked only from gql_legacy — non-enforcing validator.
        self.purge_user = SingleEntityActionProcessor(
            user_service.purge_user,
            action_monitors,
            validators=[legacy_single_entity_validator],
        )
        self.purge_user_by_id = SingleEntityActionProcessor(
            user_service.purge_user_by_id,
            action_monitors,
            validators=[validators.rbac.single_entity],
        )
        # Bulk actions without RBAC (special handling)
        self.bulk_create_users = ActionProcessor(user_service.bulk_create_users, action_monitors)
        self.bulk_modify_users = ActionProcessor(user_service.bulk_modify_users, action_monitors)
        self.bulk_purge_users = ActionProcessor(user_service.bulk_purge_users, action_monitors)
        # Internal/stats actions without RBAC
        self.user_month_stats = ActionProcessor(user_service.user_month_stats, action_monitors)
        self.admin_month_stats = ActionProcessor(user_service.admin_month_stats, action_monitors)
        self.search_users = ActionProcessor(user_service.search_users, action_monitors)
        self.issue_my_keypair = ActionProcessor(user_service.issue_my_keypair, action_monitors)
        self.revoke_my_keypair = ActionProcessor(user_service.revoke_my_keypair, action_monitors)
        self.switch_my_main_access_key = ActionProcessor(
            user_service.switch_my_main_access_key, action_monitors
        )
        self.update_my_keypair = ActionProcessor(user_service.update_my_keypair, action_monitors)
        self.search_my_keypairs = ActionProcessor(user_service.search_my_keypairs, action_monitors)
        # Admin keypair operations
        self.admin_create_keypair = ActionProcessor(
            user_service.admin_create_keypair, action_monitors
        )
        self.admin_update_keypair = ActionProcessor(
            user_service.admin_update_keypair, action_monitors
        )
        self.admin_delete_keypair = ActionProcessor(
            user_service.admin_delete_keypair, action_monitors
        )
        self.admin_search_keypairs = ActionProcessor(
            user_service.admin_search_keypairs, action_monitors
        )
        self.admin_get_keypair = ActionProcessor(user_service.admin_get_keypair, action_monitors)
        # Admin SSH keypair operations
        self.admin_register_ssh_keypair = ActionProcessor(
            user_service.admin_register_ssh_keypair, action_monitors
        )
        self.admin_delete_ssh_keypair = ActionProcessor(
            user_service.admin_delete_ssh_keypair, action_monitors
        )
        self.admin_get_ssh_keypair = ActionProcessor(
            user_service.admin_get_ssh_keypair, action_monitors
        )

    @override
    def supported_actions(self) -> list[ActionSpec]:
        return [
            CreateUserAction.spec(),
            BulkCreateUserAction.spec(),
            ModifyUserAction.spec(),
            ModifyUserByIdAction.spec(),
            BulkModifyUserAction.spec(),
            DeleteUserAction.spec(),
            DeleteUserByIdAction.spec(),
            GetUserAction.spec(),
            PurgeUserAction.spec(),
            PurgeUserByIdAction.spec(),
            BulkPurgeUserAction.spec(),
            UserMonthStatsAction.spec(),
            AdminMonthStatsAction.spec(),
            SearchUsersAction.spec(),
            SearchUsersByDomainAction.spec(),
            SearchUsersByProjectAction.spec(),
            SearchUsersByRoleAction.spec(),
            IssueMyKeypairAction.spec(),
            RevokeMyKeypairAction.spec(),
            SwitchMyMainAccessKeyAction.spec(),
            UpdateMyKeypairAction.spec(),
            SearchMyKeypairsAction.spec(),
            SearchKeypairsByResourcePolicyAction.spec(),
            AdminCreateKeypairAction.spec(),
            AdminUpdateKeypairAction.spec(),
            AdminDeleteKeypairAction.spec(),
            AdminSearchKeypairsAction.spec(),
            AdminGetKeypairAction.spec(),
            AdminRegisterSSHKeypairAction.spec(),
            AdminDeleteSSHKeypairAction.spec(),
            AdminGetSSHKeypairAction.spec(),
        ]
