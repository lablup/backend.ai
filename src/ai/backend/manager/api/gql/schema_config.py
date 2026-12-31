"""Strawberry configuration shared by the manager GQL schemas."""

from __future__ import annotations

from collections.abc import Callable, Mapping
from dataclasses import dataclass, field
from typing import Any, final

import strawberry
from strawberry.schema.config import StrawberryConfig
from strawberry.types.scalar import ScalarDefinition

from ai.backend.common.meta.meta import NEXT_RELEASE_VERSION
from ai.backend.common.tristate.unset import UNSET
from ai.backend.manager.api.gql.base import BigInt
from ai.backend.manager.errors.api import GraphQLFieldNotSelected


@final
class MissingRejectingResolver:
    """Resolver of fields without their own resolver: rejects a value the request did not select."""

    def __call__(self, source: Any, name: str) -> object:
        value = getattr(source, name)
        if value is UNSET:
            raise GraphQLFieldNotSelected(extra_msg=name)
        return value


def _scalar_map() -> Mapping[object, ScalarDefinition]:
    return {
        BigInt: strawberry.scalar(
            name="BigInt",
            description=f"Added in {NEXT_RELEASE_VERSION}. Integer that may exceed the 32-bit range of Int.",
            serialize=int,
            parse_value=int,
        ),
    }


@dataclass
class GQLSchemaConfig(StrawberryConfig):
    default_resolver: Callable[[Any, str], object] = field(default_factory=MissingRejectingResolver)
    scalar_map: Mapping[object, ScalarDefinition] = field(default_factory=_scalar_map)
