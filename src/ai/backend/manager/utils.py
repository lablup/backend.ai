from typing import Any
from uuid import UUID

import sqlalchemy as sa
from sqlalchemy.ext.asyncio import AsyncConnection as SAConnection
from sqlalchemy.ext.asyncio import AsyncSession as SASession

<<<<<<< HEAD
=======
from ai.backend.common.data.entity.domain import DomainName
from ai.backend.common.data.entity.project import ProjectEntityType
>>>>>>> 023808b21 (fix(BAI-2005): let a superadmin create their own session in any project (#17577))
from ai.backend.common.types import AccessKey

from .data.permission.types import EntityType, ScopeType
from .data.user.types import SessionOwnerContext
from .errors.api import InvalidAPIParameters
from .errors.auth import AccessKeyNotFound, UserNotFound
from .errors.common import InternalServerError
from .models.domain import domains
from .models.group import groups
from .models.keypair import keypairs
from .models.rbac_models.association_scopes_entities import AssociationScopesEntitiesRow
from .models.resource_policy import keypair_resource_policies
from .models.user import UserRole, users


def check_if_requester_is_eligible_to_act_as_target_user(
    requester_role: UserRole,
    requester_domain: str,
    target_role: UserRole,
    target_domain: str,
) -> bool:
    if requester_role == UserRole.SUPERADMIN:
        pass
    elif requester_role == UserRole.ADMIN:
        if requester_domain != target_domain:
            raise RuntimeError(
                "Domain-admins can perform operations on behalf of "
                "other users in the same domain only.",
            )
        if target_role == UserRole.SUPERADMIN:
            raise RuntimeError(
                "Domain-admins cannot perform operations on behalf of super-admins.",
            )
        pass
    else:
        raise RuntimeError(
            "Only admins can perform operations on behalf of other users.",
        )
    return True


async def check_if_requester_is_eligible_to_act_as_target_user_uuid(
    conn: SAConnection,
    requester_role: UserRole,
    requester_domain: str,
    target_user_uuid: UUID,
) -> bool:
    query = (
        sa.select(users.c.domain_name, users.c.role)
        .select_from(users)
        .where(users.c.uuid == target_user_uuid)
    )
    result = await conn.execute(query)
    row = result.first()
    if row is None:
        raise UserNotFound("Unknown target user")
    owner_domain = row.domain_name
    owner_role = row.role
    return check_if_requester_is_eligible_to_act_as_target_user(
        requester_role,
        requester_domain,
        owner_role,
        owner_domain,
    )


async def query_userinfo(
    conn: SAConnection,
    requester_uuid: UUID,
    requester_access_key: AccessKey,
    requester_role: UserRole,
    requester_domain: str,
    keypair_resource_policy: dict[str, Any] | None,
    requesting_domain: str,
    requesting_group: str | UUID,
    query_on_behalf_of: AccessKey | None = None,
) -> SessionOwnerContext:
    if query_on_behalf_of is not None and query_on_behalf_of != requester_access_key:
        owner_access_key = query_on_behalf_of
    else:
        owner_access_key = requester_access_key

    owner_uuid = None
    group_id = None
    resource_policy = None

    if keypair_resource_policy is None or requester_access_key != owner_access_key:
        # The session is for another keypair: read its owner and resource policy.
        query = (
            sa.select(
                keypairs.c.user,
                keypairs.c.resource_policy,
                users.c.role,
                users.c.domain_name,
            )
            .select_from(sa.join(keypairs, users, keypairs.c.user == users.c.uuid))
            .where(keypairs.c.access_key == owner_access_key)
        )
        result = await conn.execute(query)
        row = result.first()
        if row is None:
            raise AccessKeyNotFound("Unknown owner access key")
        if row.role is None:
            raise InternalServerError(f"Owner user has no role assigned (owner_uuid={row.user})")
        owner_domain = row.domain_name
        owner_uuid = row.user
        actual_owner_role: UserRole = row.role
        role_for_group_resolution: UserRole
        if owner_access_key == requester_access_key:
            role_for_group_resolution = actual_owner_role
        elif owner_uuid == requester_uuid:
            # Another keypair of the requester is their own session, not a delegation.
            # A superadmin may work in any project; anyone else must be a member.
            role_for_group_resolution = (
                UserRole.SUPERADMIN if requester_role == UserRole.SUPERADMIN else UserRole.USER
            )
        else:
            check_if_requester_is_eligible_to_act_as_target_user(
                requester_role,
                requester_domain,
                actual_owner_role,
                owner_domain,
            )
            # For delegated sessions, the owner's actual role determines group access.
            role_for_group_resolution = actual_owner_role
        query = (
            sa.select(keypair_resource_policies)
            .select_from(keypair_resource_policies)
            .where(keypair_resource_policies.c.name == row.resource_policy)
        )
        result = await conn.execute(query)
        _resource_policy = result.first()
        resource_policy = dict(_resource_policy._mapping) if _resource_policy else {}
    else:
        # Normal case when the user is creating her/his own session.
        owner_domain = requester_domain
        owner_uuid = requester_uuid
        actual_owner_role = requester_role
        # Own-session creation: a superadmin may work in any project, anyone else goes
        # through the USER path, which enforces explicit project membership.
        role_for_group_resolution = (
            UserRole.SUPERADMIN if requester_role == UserRole.SUPERADMIN else UserRole.USER
        )
        resource_policy = keypair_resource_policy or {}

    query = (
        sa.select(domains.c.name)
        .select_from(domains)
        .where(
            (domains.c.name == owner_domain) & (domains.c.is_active),
        )
    )
    qresult = await conn.execute(query)
    domain_name = qresult.scalar()
    if domain_name is None:
        raise InvalidAPIParameters(f"Invalid or inactive domain: {owner_domain}")

    if isinstance(requesting_group, str):
        group_match_query = groups.c.name == requesting_group
    else:
        group_match_query = groups.c.id == requesting_group
    project_domain = owner_domain
    if role_for_group_resolution == UserRole.SUPERADMIN:
        # superadmin can spawn container in any designated group: by id in any domain,
        # by name in the requesting domain.
        query = (
            sa.select(groups.c.id, groups.c.domain_name)
            .select_from(groups.join(domains, groups.c.domain_name == domains.c.name))
            .where(
                (
                    sa.true()
                    if isinstance(requesting_group, UUID)
                    else groups.c.domain_name == requesting_domain
                )
                & (group_match_query)
                & (groups.c.is_active)
                & (domains.c.is_active),
            )
        )
        group_row = (await conn.execute(query)).first()
        if group_row is not None:
            group_id = group_row.id
            project_domain = group_row.domain_name
    elif role_for_group_resolution == UserRole.ADMIN:
        # domain-admin can spawn container in any group in the same domain.
        if requesting_domain != owner_domain:
            raise InvalidAPIParameters("You can only set the domain to the owner's domain.")
        query = (
            sa.select(groups.c.id)
            .select_from(groups)
            .where(
                (groups.c.domain_name == owner_domain) & (group_match_query) & (groups.c.is_active),
            )
        )
        qresult = await conn.execute(query)
        group_id = qresult.scalar()
    else:
        # normal users can spawn containers in their group and domain.
        if requesting_domain != owner_domain:
            raise InvalidAPIParameters("You can only set the domain to your domain.")
        query = (
            sa.select(groups.c.id)
            .select_from(
                groups.join(
                    AssociationScopesEntitiesRow,
                    AssociationScopesEntitiesRow.scope_id == sa.cast(groups.c.id, sa.String),
                )
            )
            .where(
                (AssociationScopesEntitiesRow.scope_type == ScopeType.PROJECT)
                & (AssociationScopesEntitiesRow.entity_type == EntityType.USER)
                & (AssociationScopesEntitiesRow.entity_id == str(owner_uuid))
                & (groups.c.domain_name == owner_domain)
                & (group_match_query)
                & (groups.c.is_active),
            )
        )
        qresult = await conn.execute(query)
        group_id = qresult.scalar()
    if group_id is None:
        raise InvalidAPIParameters(
            f"Invalid group ({requesting_group}): "
            "the group does not exist, is inactive, or the user is not a member."
        )

    return SessionOwnerContext(
        owner_uuid=owner_uuid,
        group_id=group_id,
        resource_policy=resource_policy,
        owner_role=actual_owner_role,
        session_domain=DomainName(project_domain),
    )


# TODO: Replace this with query_userinfo() by obtaining the underlying connection
async def query_userinfo_from_session(
    db_sess: SASession,
    requester_uuid: UUID,
    requester_access_key: AccessKey,
    requester_role: UserRole,
    requester_domain: str,
    keypair_resource_policy: dict[str, Any] | None,
    requesting_domain: str,
    requesting_group: str | UUID,
    query_on_behalf_of: AccessKey | None = None,
) -> SessionOwnerContext:
    """Version of query_userinfo that accepts SASession instead of SAConnection."""
    if query_on_behalf_of is not None and query_on_behalf_of != requester_access_key:
        owner_access_key = query_on_behalf_of
    else:
        owner_access_key = requester_access_key

    owner_uuid = None
    group_id = None
    resource_policy = None

    if keypair_resource_policy is None or requester_access_key != owner_access_key:
        # The session is for another keypair: read its owner and resource policy.
        query = (
            sa.select(
                keypairs.c.user,
                keypairs.c.resource_policy,
                users.c.role,
                users.c.domain_name,
            )
            .select_from(sa.join(keypairs, users, keypairs.c.user == users.c.uuid))
            .where(keypairs.c.access_key == owner_access_key)
        )
        result = await db_sess.execute(query)
        row = result.first()
        if row is None:
            raise AccessKeyNotFound("Unknown owner access key")
        if row.role is None:
            raise InternalServerError(f"Owner user has no role assigned (owner_uuid={row.user})")
        owner_domain = row.domain_name
        owner_uuid = row.user
        actual_owner_role: UserRole = row.role
        role_for_group_resolution: UserRole
        if owner_access_key == requester_access_key:
            role_for_group_resolution = actual_owner_role
        elif owner_uuid == requester_uuid:
            # Another keypair of the requester is their own session, not a delegation.
            role_for_group_resolution = UserRole.USER
        else:
            check_if_requester_is_eligible_to_act_as_target_user(
                requester_role,
                requester_domain,
                actual_owner_role,
                owner_domain,
            )
            # For delegated sessions, the owner's actual role determines group access.
            role_for_group_resolution = actual_owner_role
        query = (
            sa.select(keypair_resource_policies)
            .select_from(keypair_resource_policies)
            .where(keypair_resource_policies.c.name == row.resource_policy)
        )
        result = await db_sess.execute(query)
        _resource_policy = result.first()
        resource_policy = dict(_resource_policy._mapping) if _resource_policy else {}
    else:
        # Normal case when the user is creating her/his own session.
        owner_domain = requester_domain
        owner_uuid = requester_uuid
        actual_owner_role = requester_role
        # Own-session creation always goes through the USER path to enforce
        # explicit project membership, regardless of the requester's actual role.
        role_for_group_resolution = UserRole.USER
        resource_policy = keypair_resource_policy or {}

    query = (
        sa.select(domains.c.name)
        .select_from(domains)
        .where(
            (domains.c.name == owner_domain) & (domains.c.is_active),
        )
    )
    qresult = await db_sess.execute(query)
    domain_name = qresult.scalar()
    if domain_name is None:
        raise InvalidAPIParameters(f"Invalid or inactive domain: {owner_domain}")

    if isinstance(requesting_group, str):
        group_match_query = groups.c.name == requesting_group
    else:
        group_match_query = groups.c.id == requesting_group
    if role_for_group_resolution == UserRole.SUPERADMIN:
        # superadmin can spawn container in any designated domain/group.
        query = (
            sa.select(groups.c.id)
            .select_from(groups)
            .where(
                (groups.c.domain_name == requesting_domain)
                & (group_match_query)
                & (groups.c.is_active),
            )
        )
        qresult = await db_sess.execute(query)
        group_id = qresult.scalar()
    elif role_for_group_resolution == UserRole.ADMIN:
        # domain-admin can spawn container in any group in the same domain.
        if requesting_domain != owner_domain:
            raise InvalidAPIParameters("You can only set the domain to the owner's domain.")
        query = (
            sa.select(groups.c.id)
            .select_from(groups)
            .where(
                (groups.c.domain_name == owner_domain) & (group_match_query) & (groups.c.is_active),
            )
        )
        qresult = await db_sess.execute(query)
        group_id = qresult.scalar()
    else:
        # normal users can spawn containers in their group and domain.
        if requesting_domain != owner_domain:
            raise InvalidAPIParameters("You can only set the domain to your domain.")
        query = (
            sa.select(groups.c.id)
            .select_from(
                groups.join(
                    AssociationScopesEntitiesRow,
                    AssociationScopesEntitiesRow.scope_id == sa.cast(groups.c.id, sa.String),
                )
            )
            .where(
                (AssociationScopesEntitiesRow.scope_type == ScopeType.PROJECT)
                & (AssociationScopesEntitiesRow.entity_type == EntityType.USER)
                & (AssociationScopesEntitiesRow.entity_id == str(owner_uuid))
                & (groups.c.domain_name == owner_domain)
                & (group_match_query)
                & (groups.c.is_active),
            )
        )
        qresult = await db_sess.execute(query)
        group_id = qresult.scalar()
    if group_id is None:
        raise InvalidAPIParameters(
            f"Invalid group ({requesting_group}): "
            "the group does not exist, is inactive, or the user is not a member."
        )

    return SessionOwnerContext(
        owner_uuid=owner_uuid,
        group_id=group_id,
        resource_policy=resource_policy,
        owner_role=actual_owner_role,
        session_domain=DomainName(owner_domain),
    )
