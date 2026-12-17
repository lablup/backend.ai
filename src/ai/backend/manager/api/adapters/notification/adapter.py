"""Notification domain adapter - Pydantic-in/Pydantic-out transport layer."""

from __future__ import annotations

from collections.abc import Callable, Sequence
from typing import assert_never
from uuid import UUID

from ai.backend.common.api_handlers import BaseResponseModel
from ai.backend.common.data.entity.notification import (
    NotificationChannelID,
    NotificationRuleID,
)
from ai.backend.common.data.notification import (
    NotificationChannelType,
    NotificationRuleType,
    WebhookSpec,
)
from ai.backend.common.data.notification.types import (
    EmailMessage,
    EmailSpec,
    SMTPAuth,
    SMTPConnection,
)
from ai.backend.common.dto.manager.v2.common import PartialBulkFailure, PartialBulkPayload
from ai.backend.common.dto.manager.v2.notification.request import (
    CreateNotificationChannelInput,
    CreateNotificationRuleInput,
    NotificationChannelFilter,
    NotificationChannelOrder,
    NotificationChannelSpecInputDTO,
    NotificationRuleFilter,
    NotificationRuleOrder,
    PartialBulkPurgeNotificationChannelsInput,
    PartialBulkPurgeNotificationRulesInput,
    PartialBulkUpdateNotificationChannelsInput,
    PartialBulkUpdateNotificationRulesInput,
    SearchNotificationChannelsInput,
    SearchNotificationRulesInput,
    UpdateNotificationChannelInput,
    UpdateNotificationRuleInput,
    ValidateNotificationChannelInput,
    ValidateNotificationRuleInput,
)
from ai.backend.common.dto.manager.v2.notification.response import (
    CreateNotificationChannelPayload,
    CreateNotificationRulePayload,
    GetNotificationChannelPayload,
    GetNotificationRulePayload,
    NotificationChannelNode,
    NotificationRuleNode,
    PurgeNotificationChannelPayload,
    PurgeNotificationRulePayload,
    SearchNotificationChannelsPayload,
    SearchNotificationRulesPayload,
    UpdateNotificationChannelPayload,
    UpdateNotificationRulePayload,
    ValidateNotificationChannelPayload,
    ValidateNotificationRulePayload,
)
from ai.backend.common.dto.manager.v2.notification.types import (
    EmailMessageInfo,
    EmailSpecInfo,
    NotificationChannelOrderField,
    NotificationChannelSpecInfo,
    NotificationChannelTypeDTO,
    NotificationRuleOrderField,
    NotificationRuleTypeDTO,
    OrderDirection,
    SMTPAuthInfo,
    SMTPConnectionInfo,
    WebhookSpecInfo,
)
from ai.backend.manager.actions.v2.bulk.result import PartialBulkResult
from ai.backend.manager.api.adapter_options.pagination.pagination import PaginationSpec
from ai.backend.manager.api.adapters.base import BaseAdapter
from ai.backend.manager.data.notification.types import NotificationChannelData, NotificationRuleData
from ai.backend.manager.errors.notification import InvalidNotificationSpec
from ai.backend.manager.models.clauses import QueryCondition, QueryOrder
from ai.backend.manager.models.condition_utils import (
    combine_conditions_and,
    combine_conditions_or,
    negate_conditions,
)
from ai.backend.manager.models.notification.creators import (
    NotificationChannelCreator,
    NotificationRuleCreator,
)
from ai.backend.manager.models.notification.row import NotificationChannelRow, NotificationRuleRow
from ai.backend.manager.models.notification.searchable_fields import (
    NotificationChannelSearchableFields,
    NotificationRuleSearchableFields,
)
from ai.backend.manager.models.notification.searchers import (
    NotificationChannelSearcher,
    NotificationRuleSearcher,
)
from ai.backend.manager.models.notification.updaters import (
    NotificationChannelUpdater,
    NotificationRuleUpdater,
    channel_type_of,
)
from ai.backend.manager.models.specs.searcher import GlobalSearcher
from ai.backend.manager.services.notification.actions.bulk_get_channels import (
    BulkGetChannelsAction,
)
from ai.backend.manager.services.notification.actions.bulk_get_rules import BulkGetRulesAction
from ai.backend.manager.services.notification.actions.create_channel import CreateChannelAction
from ai.backend.manager.services.notification.actions.create_rule import CreateRuleAction
from ai.backend.manager.services.notification.actions.get_channel import GetChannelAction
from ai.backend.manager.services.notification.actions.get_rule import GetRuleAction
from ai.backend.manager.services.notification.actions.list_channels import SearchChannelsAction
from ai.backend.manager.services.notification.actions.list_rules import SearchRulesAction
from ai.backend.manager.services.notification.actions.partial_bulk_purge_channels import (
    PartialBulkPurgeChannelsAction,
)
from ai.backend.manager.services.notification.actions.partial_bulk_purge_rules import (
    PartialBulkPurgeRulesAction,
)
from ai.backend.manager.services.notification.actions.partial_bulk_update_channels import (
    PartialBulkUpdateChannelsAction,
)
from ai.backend.manager.services.notification.actions.partial_bulk_update_rules import (
    PartialBulkUpdateRulesAction,
)
from ai.backend.manager.services.notification.actions.purge_channel import PurgeChannelAction
from ai.backend.manager.services.notification.actions.purge_rule import PurgeRuleAction
from ai.backend.manager.services.notification.actions.update_channel import UpdateChannelAction
from ai.backend.manager.services.notification.actions.update_rule import UpdateRuleAction
from ai.backend.manager.services.notification.actions.validate_channel import ValidateChannelAction
from ai.backend.manager.services.notification.actions.validate_rule import ValidateRuleAction
from ai.backend.manager.services.notification.processors import NotificationProcessors
from ai.backend.manager.types import OptionalState, TriState


def _spec_input_to_domain(spec: NotificationChannelSpecInputDTO) -> WebhookSpec | EmailSpec:
    """Convert NotificationChannelSpecInputDTO to domain WebhookSpec or EmailSpec."""
    if spec.webhook is not None:
        return WebhookSpec(url=spec.webhook.url)
    if spec.email is not None:
        return EmailSpec(
            smtp=SMTPConnection(
                host=spec.email.smtp.host,
                port=spec.email.smtp.port,
                use_tls=spec.email.smtp.use_tls,
                timeout=spec.email.smtp.timeout,
            ),
            message=EmailMessage(
                from_email=spec.email.message.from_email,
                to_emails=spec.email.message.to_emails,
                subject_template=spec.email.message.subject_template,
            ),
            auth=SMTPAuth(
                username=spec.email.auth.username,
                password=spec.email.auth.password,
            )
            if spec.email.auth is not None
            else None,
        )
    raise InvalidNotificationSpec("Exactly one of webhook or email must be set")


def _spec_for_channel_type(
    spec: NotificationChannelSpecInputDTO, channel_type: NotificationChannelType
) -> WebhookSpec | EmailSpec:
    """Convert the spec input, refusing a spec of another kind than ``channel_type``."""
    domain_spec = _spec_input_to_domain(spec)
    if channel_type_of(domain_spec) != channel_type:
        raise InvalidNotificationSpec(
            f"The spec does not match the channel type {channel_type.value}"
        )
    return domain_spec


def _channel_pagination_spec() -> PaginationSpec:
    return PaginationSpec(
        forward_order=NotificationChannelSearchableFields.own.created_at.order.apply(
            ascending=False
        ),
        cursor_column=NotificationChannelRow.id,
    )


def _rule_pagination_spec() -> PaginationSpec:
    return PaginationSpec(
        forward_order=NotificationRuleSearchableFields.own.created_at.order.apply(ascending=False),
        cursor_column=NotificationRuleRow.id,
    )


class NotificationAdapter(BaseAdapter):
    """Adapter for notification domain operations (channel + rule)."""

    _notification: NotificationProcessors

    def __init__(self, notification: NotificationProcessors) -> None:
        self._notification = notification

    async def batch_load_channels_by_ids(
        self, ids: Sequence[NotificationChannelID]
    ) -> list[NotificationChannelNode | Exception | None]:
        """Batch load notification channels by ID for DataLoader use, checked per channel."""
        if not ids:
            return []
        result = await self._notification.bulk_get_channels.run(
            BulkGetChannelsAction(ids=[NotificationChannelID(channel_id) for channel_id in ids])
        )
        return [
            self._channel_data_to_dto(item.value)
            if item.value is not None
            else self.batch_load_failure(item.error)
            for item in result.items
        ]

    async def batch_load_rules_by_ids(
        self, ids: Sequence[NotificationRuleID]
    ) -> list[NotificationRuleNode | Exception | None]:
        """Batch load notification rules by ID for DataLoader use, checked per rule."""
        if not ids:
            return []
        result = await self._notification.bulk_get_rules.run(
            BulkGetRulesAction(ids=[NotificationRuleID(rule_id) for rule_id in ids])
        )
        return [
            self._rule_data_to_dto(item.value)
            if item.value is not None
            else self.batch_load_failure(item.error)
            for item in result.items
        ]

    # ------------------------------------------------------------------ channels

    async def create_channel(
        self,
        input: CreateNotificationChannelInput,
        created_by: UUID,
    ) -> CreateNotificationChannelPayload:
        """Create a new notification channel."""
        channel_type = NotificationChannelType(input.channel_type.value)
        creator = NotificationChannelCreator(
            name=input.name,
            description=input.description,
            channel_type=channel_type,
            spec=_spec_for_channel_type(input.spec, channel_type),
            enabled=input.enabled,
            created_by=created_by,
        )

        action_result = await self._notification.create_channel.run(
            CreateChannelAction(creator=creator)
        )

        return CreateNotificationChannelPayload(
            channel=self._channel_data_to_dto(action_result.data)
        )

    async def get_channel(self, channel_id: UUID) -> GetNotificationChannelPayload:
        """Get a notification channel by ID."""
        action_result = await self._notification.get_channel.run(
            GetChannelAction(channel_id=NotificationChannelID(channel_id))
        )

        return GetNotificationChannelPayload(item=self._channel_data_to_dto(action_result.data))

    async def update_channel(
        self,
        channel_id: UUID,
        input: UpdateNotificationChannelInput,
    ) -> UpdateNotificationChannelPayload:
        """Update an existing notification channel."""
        updater = self._build_channel_updater(NotificationChannelID(channel_id), input)

        action_result = await self._notification.update_channel.run(
            UpdateChannelAction(updater=updater)
        )

        return UpdateNotificationChannelPayload(
            channel=self._channel_data_to_dto(action_result.data)
        )

    async def purge_channel(self, channel_id: UUID) -> PurgeNotificationChannelPayload:
        """Permanently remove a notification channel."""
        await self._notification.purge_channel.run(
            PurgeChannelAction(channel_id=NotificationChannelID(channel_id))
        )

        return PurgeNotificationChannelPayload(id=channel_id, entity_id=channel_id)

    async def partial_bulk_update_channels(
        self, input: PartialBulkUpdateNotificationChannelsInput
    ) -> PartialBulkPayload[NotificationChannelNode]:
        """Update several notification channels, answering for each one."""
        result = await self._notification.partial_bulk_update_channels.run(
            PartialBulkUpdateChannelsAction(
                updaters=[
                    self._build_channel_updater(NotificationChannelID(item.id), item)
                    for item in input.items
                ]
            )
        )
        return self._to_partial_bulk_payload(result, self._channel_data_to_dto)

    async def partial_bulk_purge_channels(
        self, input: PartialBulkPurgeNotificationChannelsInput
    ) -> PartialBulkPayload[NotificationChannelNode]:
        """Permanently remove several notification channels, answering for each one."""
        result = await self._notification.partial_bulk_purge_channels.run(
            PartialBulkPurgeChannelsAction(
                ids=[NotificationChannelID(channel_id) for channel_id in input.ids]
            )
        )
        return self._to_partial_bulk_payload(result, self._channel_data_to_dto)

    # ------------------------------------------------------------------ rules

    async def create_rule(
        self,
        input: CreateNotificationRuleInput,
        created_by: UUID,
    ) -> CreateNotificationRulePayload:
        """Create a new notification rule."""
        creator = NotificationRuleCreator(
            name=input.name,
            description=input.description,
            rule_type=NotificationRuleType(input.rule_type.value),
            channel_id=NotificationChannelID(input.channel_id),
            message_template=input.message_template,
            enabled=input.enabled,
            created_by=created_by,
        )

        action_result = await self._notification.create_rule.run(CreateRuleAction(creator=creator))

        return CreateNotificationRulePayload(rule=self._rule_data_to_dto(action_result.data))

    async def get_rule(self, rule_id: UUID) -> GetNotificationRulePayload:
        """Get a notification rule by ID."""
        action_result = await self._notification.get_rule.run(
            GetRuleAction(rule_id=NotificationRuleID(rule_id))
        )

        return GetNotificationRulePayload(item=self._rule_data_to_dto(action_result.data))

    async def update_rule(
        self,
        rule_id: UUID,
        input: UpdateNotificationRuleInput,
    ) -> UpdateNotificationRulePayload:
        """Update an existing notification rule."""
        updater = self._build_rule_updater(NotificationRuleID(rule_id), input)

        action_result = await self._notification.update_rule.run(UpdateRuleAction(updater=updater))

        return UpdateNotificationRulePayload(rule=self._rule_data_to_dto(action_result.data))

    async def purge_rule(self, rule_id: UUID) -> PurgeNotificationRulePayload:
        """Permanently remove a notification rule."""
        await self._notification.purge_rule.run(
            PurgeRuleAction(rule_id=NotificationRuleID(rule_id))
        )

        return PurgeNotificationRulePayload(id=rule_id, entity_id=rule_id)

    async def partial_bulk_update_rules(
        self, input: PartialBulkUpdateNotificationRulesInput
    ) -> PartialBulkPayload[NotificationRuleNode]:
        """Update several notification rules, answering for each one."""
        result = await self._notification.partial_bulk_update_rules.run(
            PartialBulkUpdateRulesAction(
                updaters=[
                    self._build_rule_updater(NotificationRuleID(item.id), item)
                    for item in input.items
                ]
            )
        )
        return self._to_partial_bulk_payload(result, self._rule_data_to_dto)

    async def partial_bulk_purge_rules(
        self, input: PartialBulkPurgeNotificationRulesInput
    ) -> PartialBulkPayload[NotificationRuleNode]:
        """Permanently remove several notification rules, answering for each one."""
        result = await self._notification.partial_bulk_purge_rules.run(
            PartialBulkPurgeRulesAction(ids=[NotificationRuleID(rule_id) for rule_id in input.ids])
        )
        return self._to_partial_bulk_payload(result, self._rule_data_to_dto)

    async def validate_channel(
        self, input: ValidateNotificationChannelInput
    ) -> ValidateNotificationChannelPayload:
        """Validate a notification channel by sending a test message."""
        await self._notification.validate_channel.run(
            ValidateChannelAction(
                channel_id=NotificationChannelID(input.id), test_message=input.test_message
            )
        )
        return ValidateNotificationChannelPayload(id=input.id)

    async def validate_rule(
        self, input: ValidateNotificationRuleInput
    ) -> ValidateNotificationRulePayload:
        """Validate a notification rule by rendering its template with test data."""
        action_result = await self._notification.validate_rule.run(
            ValidateRuleAction(
                rule_id=NotificationRuleID(input.id),
                notification_data=input.notification_data or {},
            )
        )
        return ValidateNotificationRulePayload(message=action_result.message)

    async def search_channels(
        self, input: SearchNotificationChannelsInput
    ) -> SearchNotificationChannelsPayload:
        """Search notification channels with filter, order, and pagination."""
        conditions = self._convert_channel_filter(input.filter) if input.filter else []
        orders = self._convert_channel_orders(input.order) if input.order else []
        searcher = self._build_searcher(
            NotificationChannelSearcher,
            conditions=conditions,
            orders=orders,
            pagination_spec=_channel_pagination_spec(),
            first=input.first,
            after=input.after,
            last=input.last,
            before=input.before,
            limit=input.limit,
            offset=input.offset,
        )

        action_result = await self._notification.search_channels.run(
            SearchChannelsAction(searcher=GlobalSearcher(used_by=(), searcher=searcher))
        )

        return SearchNotificationChannelsPayload(
            items=[self._channel_data_to_dto(d) for d in action_result.items],
            total_count=action_result.total_count,
            has_next_page=action_result.has_next_page,
            has_previous_page=action_result.has_previous_page,
        )

    async def search_rules(
        self, input: SearchNotificationRulesInput
    ) -> SearchNotificationRulesPayload:
        """Search notification rules with filter, order, and pagination."""
        conditions = self._convert_rule_filter(input.filter) if input.filter else []
        orders = self._convert_rule_orders(input.order) if input.order else []
        searcher = self._build_searcher(
            NotificationRuleSearcher,
            conditions=conditions,
            orders=orders,
            pagination_spec=_rule_pagination_spec(),
            first=input.first,
            after=input.after,
            last=input.last,
            before=input.before,
            limit=input.limit,
            offset=input.offset,
        )

        action_result = await self._notification.search_rules.run(
            SearchRulesAction(searcher=GlobalSearcher(used_by=(), searcher=searcher))
        )

        return SearchNotificationRulesPayload(
            items=[self._rule_data_to_dto(d) for d in action_result.items],
            total_count=action_result.total_count,
            has_next_page=action_result.has_next_page,
            has_previous_page=action_result.has_previous_page,
        )

    # ------------------------------------------------------------------ helpers

    def _to_partial_bulk_payload[TData, TNode: BaseResponseModel](
        self, result: PartialBulkResult[TData], to_node: Callable[[TData], TNode]
    ) -> PartialBulkPayload[TNode]:
        return PartialBulkPayload[TNode](
            successes=[to_node(item.value) for item in result.items if item.value is not None],
            failed=[
                PartialBulkFailure(id=item.entity_id, message=str(item.error))
                for item in result.items
                if item.error is not None
            ],
        )

    @staticmethod
    def _channel_data_to_dto(data: NotificationChannelData) -> NotificationChannelNode:
        """Convert NotificationChannelData to NotificationChannelNode DTO."""
        spec_info: NotificationChannelSpecInfo
        match data.channel_type:
            case NotificationChannelType.WEBHOOK:
                if not isinstance(data.spec, WebhookSpec):
                    raise InvalidNotificationSpec(
                        f"Expected WebhookSpec for WEBHOOK channel, got {type(data.spec).__name__}"
                    )
                spec_info = NotificationChannelSpecInfo(
                    channel_type=NotificationChannelTypeDTO.WEBHOOK,
                    webhook=WebhookSpecInfo(url=data.spec.url),
                )
            case NotificationChannelType.EMAIL:
                if not isinstance(data.spec, EmailSpec):
                    raise InvalidNotificationSpec(
                        f"Expected EmailSpec for EMAIL channel, got {type(data.spec).__name__}"
                    )
                spec_info = NotificationChannelSpecInfo(
                    channel_type=NotificationChannelTypeDTO.EMAIL,
                    email=EmailSpecInfo(
                        smtp=SMTPConnectionInfo(
                            host=data.spec.smtp.host,
                            port=data.spec.smtp.port,
                            use_tls=data.spec.smtp.use_tls,
                            timeout=data.spec.smtp.timeout,
                        ),
                        message=EmailMessageInfo(
                            from_email=data.spec.message.from_email,
                            to_emails=data.spec.message.to_emails,
                            subject_template=data.spec.message.subject_template,
                        ),
                        auth=(
                            SMTPAuthInfo(username=data.spec.auth.username)
                            if data.spec.auth is not None
                            else None
                        ),
                    ),
                )
            case _:
                raise InvalidNotificationSpec(f"Unsupported channel type: {data.channel_type}")
        return NotificationChannelNode(
            id=data.id,
            entity_id=data.entity_id(),
            name=data.name,
            description=data.description,
            channel_type=NotificationChannelTypeDTO(data.channel_type.value),
            spec=spec_info,
            enabled=data.enabled,
            created_at=data.created_at,
            created_by=data.created_by,
            updated_at=data.updated_at,
        )

    @classmethod
    def _rule_data_to_dto(cls, data: NotificationRuleData) -> NotificationRuleNode:
        """Convert NotificationRuleData to NotificationRuleNode DTO."""
        return NotificationRuleNode(
            id=data.id,
            entity_id=data.entity_id(),
            name=data.name,
            description=data.description,
            rule_type=NotificationRuleTypeDTO(data.rule_type.value),
            channel_id=data.channel_id,
            message_template=data.message_template,
            enabled=data.enabled,
            created_at=data.created_at,
            created_by=data.created_by,
            updated_at=data.updated_at,
        )

    @staticmethod
    def _build_channel_updater(
        channel_id: NotificationChannelID,
        input: UpdateNotificationChannelInput,
    ) -> NotificationChannelUpdater:
        return NotificationChannelUpdater(
            channel_id=channel_id,
            name=OptionalState.from_unset(input.name),
            description=TriState.from_unset(input.description),
            spec=OptionalState.from_unset(input.spec).map(_spec_input_to_domain),
            enabled=OptionalState.from_unset(input.enabled),
        )

    @staticmethod
    def _build_rule_updater(
        rule_id: NotificationRuleID,
        input: UpdateNotificationRuleInput,
    ) -> NotificationRuleUpdater:
        return NotificationRuleUpdater(
            rule_id=rule_id,
            name=OptionalState.from_unset(input.name),
            description=TriState.from_unset(input.description),
            message_template=OptionalState.from_unset(input.message_template),
            enabled=OptionalState.from_unset(input.enabled),
        )

    @staticmethod
    def _convert_channel_filter(f: NotificationChannelFilter) -> list[QueryCondition]:
        """Convert NotificationChannelFilter DTO to QueryCondition list."""
        fields = NotificationChannelSearchableFields.own
        conditions: list[QueryCondition] = []

        if f.name:
            cond = f.name.build_query_condition(
                contains_factory=fields.name.filter.contains,
                equals_factory=fields.name.filter.equals,
                starts_with_factory=fields.name.filter.starts_with,
                ends_with_factory=fields.name.filter.ends_with,
                in_factory=fields.name.filter.in_,
            )
            if cond:
                conditions.append(cond)

        if f.channel_type is not None:
            ct = f.channel_type
            if ct.equals is not None:
                conditions.append(
                    fields.channel_type.filter.equals(NotificationChannelType(ct.equals.value))
                )
            if ct.in_ is not None:
                conditions.append(
                    fields.channel_type.filter.in_([
                        NotificationChannelType(t.value) for t in ct.in_
                    ])
                )
            if ct.not_equals is not None:
                conditions.append(
                    fields.channel_type.filter.not_equals(
                        NotificationChannelType(ct.not_equals.value)
                    )
                )
            if ct.not_in is not None:
                conditions.append(
                    fields.channel_type.filter.not_in([
                        NotificationChannelType(t.value) for t in ct.not_in
                    ])
                )

        if f.enabled is not None:
            conditions.append(fields.enabled.filter.equals(f.enabled))

        if f.entity_id:
            cond = f.entity_id.build_query_condition(
                equals_factory=fields.id.filter.equals,
                in_factory=fields.id.filter.in_,
            )
            if cond:
                conditions.append(cond)

        if f.AND:
            for sub in f.AND:
                conditions.extend(NotificationAdapter._convert_channel_filter(sub))

        if f.OR:
            or_conditions: list[QueryCondition] = []
            for sub in f.OR:
                sub_conditions = NotificationAdapter._convert_channel_filter(sub)
                if sub_conditions:
                    or_conditions.append(combine_conditions_and(sub_conditions))
            if or_conditions:
                conditions.append(combine_conditions_or(or_conditions))

        if f.NOT:
            for sub in f.NOT:
                sub_conditions = NotificationAdapter._convert_channel_filter(sub)
                if sub_conditions:
                    conditions.append(negate_conditions(sub_conditions))

        return conditions

    @staticmethod
    def _convert_channel_orders(orders: list[NotificationChannelOrder]) -> list[QueryOrder]:
        """Convert NotificationChannelOrder DTO list to QueryOrder list."""
        fields = NotificationChannelSearchableFields.own
        result: list[QueryOrder] = []
        for o in orders:
            ascending = o.direction == OrderDirection.ASC
            match o.field:
                case NotificationChannelOrderField.NAME:
                    result.append(fields.name.order.apply(ascending))
                case NotificationChannelOrderField.CREATED_AT:
                    result.append(fields.created_at.order.apply(ascending))
                case NotificationChannelOrderField.UPDATED_AT:
                    result.append(fields.updated_at.order.apply(ascending))
                case _:
                    assert_never(o.field)
        return result

    @staticmethod
    def _convert_rule_filter(f: NotificationRuleFilter) -> list[QueryCondition]:
        """Convert NotificationRuleFilter DTO to QueryCondition list."""
        fields = NotificationRuleSearchableFields.own
        conditions: list[QueryCondition] = []

        if f.name:
            cond = f.name.build_query_condition(
                contains_factory=fields.name.filter.contains,
                equals_factory=fields.name.filter.equals,
                starts_with_factory=fields.name.filter.starts_with,
                ends_with_factory=fields.name.filter.ends_with,
                in_factory=fields.name.filter.in_,
            )
            if cond:
                conditions.append(cond)

        if f.rule_type is not None:
            rt = f.rule_type
            if rt.equals is not None:
                conditions.append(
                    fields.rule_type.filter.equals(NotificationRuleType(rt.equals.value))
                )
            if rt.in_ is not None:
                conditions.append(
                    fields.rule_type.filter.in_([NotificationRuleType(t.value) for t in rt.in_])
                )
            if rt.not_equals is not None:
                conditions.append(
                    fields.rule_type.filter.not_equals(NotificationRuleType(rt.not_equals.value))
                )
            if rt.not_in is not None:
                conditions.append(
                    fields.rule_type.filter.not_in([
                        NotificationRuleType(t.value) for t in rt.not_in
                    ])
                )

        if f.enabled is not None:
            conditions.append(fields.enabled.filter.equals(f.enabled))

        if f.entity_id:
            cond = f.entity_id.build_query_condition(
                equals_factory=fields.id.filter.equals,
                in_factory=fields.id.filter.in_,
            )
            if cond:
                conditions.append(cond)

        if f.AND:
            for sub in f.AND:
                conditions.extend(NotificationAdapter._convert_rule_filter(sub))

        if f.OR:
            or_conditions: list[QueryCondition] = []
            for sub in f.OR:
                sub_conditions = NotificationAdapter._convert_rule_filter(sub)
                if sub_conditions:
                    or_conditions.append(combine_conditions_and(sub_conditions))
            if or_conditions:
                conditions.append(combine_conditions_or(or_conditions))

        if f.NOT:
            for sub in f.NOT:
                sub_conditions = NotificationAdapter._convert_rule_filter(sub)
                if sub_conditions:
                    conditions.append(negate_conditions(sub_conditions))

        return conditions

    @staticmethod
    def _convert_rule_orders(orders: list[NotificationRuleOrder]) -> list[QueryOrder]:
        """Convert NotificationRuleOrder DTO list to QueryOrder list."""
        fields = NotificationRuleSearchableFields.own
        result: list[QueryOrder] = []
        for o in orders:
            ascending = o.direction == OrderDirection.ASC
            match o.field:
                case NotificationRuleOrderField.NAME:
                    result.append(fields.name.order.apply(ascending))
                case NotificationRuleOrderField.CREATED_AT:
                    result.append(fields.created_at.order.apply(ascending))
                case NotificationRuleOrderField.UPDATED_AT:
                    result.append(fields.updated_at.order.apply(ascending))
                case _:
                    assert_never(o.field)
        return result
