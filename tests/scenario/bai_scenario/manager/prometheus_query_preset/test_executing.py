"""프리셋 실행 — 질의가 모든 사용자의 지표를 읽으므로 superadmin 과 모니터 역할만 실행한다.

실행은 저장된 프리셋을 읽어 Prometheus에 질의한다. 모의 서버가 응답하는 샘플의 값이 모의
서버가 받은 질의라, 시간 창이 어떻게 들어갔는지를 응답에서 확인한다. 시간 창의 우선순위와
라벨 허용 목록은 서비스의 단위 테스트가 검사하므로 여기에는 없다.
"""

from __future__ import annotations

from collections.abc import Mapping
from dataclasses import dataclass
from datetime import UTC, datetime
from typing import Any, override
from uuid import UUID, uuid4

import pytest

from ai.backend.common.data.user.types import UserRole
from ai.backend.common.dto.manager.v2.prometheus_query_preset.request import (
    ExecuteQueryDefinitionOptionsInput,
    QueryTimeRangeInputDTO,
)
from ai.backend.common.dto.manager.v2.prometheus_query_preset.response import (
    QueryDefinitionResultInfo,
)
from ai.backend.common.errors.prometheus import (
    PrometheusQueryPresetNotFound,
)
from ai.backend.common.exception import (
    FailedToGetMetric,
)
from ai.backend.manager.api.adapters.prometheus_query_preset.adapter import (
    PrometheusQueryPresetAdapter,
)
from ai.backend.manager.errors.auth import InsufficientPrivilege
from ai.backend.manager.models.utils import ExtendedAsyncSAEngine
from ai.backend.testutils.scenario_steps import (
    Configured,
    Given,
    Says,
    Scenario,
    Then,
    When,
)
from bai_scenario.components.answers import TheCallIsRefused
from bai_scenario.components.prometheus_query_preset import (
    APresetAndACaller,
    APresetAndSomeone,
    TheQueryAnswered,
)
from bai_scenario.fakes.prometheus import RANGE
from bai_scenario.runner.acting import ActingAs
from bai_scenario.runner.planting import TestSeedingSession
from bai_scenario.runner.steps import run_scenario
from bai_scenario.seeds.prometheus_query_preset.preset import EMPTY_WITHOUT_LABELS

ENFORCEMENT = "manager.rbac.enforcement_enabled"
PRESET_WINDOW = "1h"
ASKED_WINDOW = "30s"

type Result = QueryDefinitionResultInfo
type ExecutingStep = Scenario[
    TestSeedingSession, APresetAndACaller, PrometheusQueryPresetAdapter, Result
]


@dataclass(frozen=True)
class Executing(When[APresetAndACaller, PrometheusQueryPresetAdapter, Result]):
    """미리 만들어 둔 프리셋을 실행한다. 시간 창과 조회 구간은 지정한 것만 담는다."""

    time_window: str | None = None
    over_a_range: bool = False
    other: UUID | None = None

    @override
    def operation(self) -> str:
        return "execute_preset"

    @override
    def describe(self, laid: APresetAndACaller) -> str:
        target = "존재하지 않는 id" if self.other is not None else laid.preset.name
        target_en = "an absent id" if self.other is not None else laid.preset.name
        how: list[str] = []
        how_en: list[str] = []
        if self.time_window is not None:
            how.append(f"시간 창 {self.time_window}")
            how_en.append(f"time window {self.time_window}")
        if self.over_a_range:
            how.append("조회 구간 지정")
            how_en.append("a query range given")
        return Says(
            f"{laid.caller.username}이 {target} 실행합니다 "
            f"({', '.join(how) or '아무것도 지정하지 않음'})",
            english=(
                f"{laid.caller.username} runs {target_en} ({', '.join(how_en) or 'nothing given'})"
            ),
        )

    @override
    async def call(self, adapter: PrometheusQueryPresetAdapter, laid: APresetAndACaller) -> Result:
        wanted = self.other if self.other is not None else laid.preset.id
        options = ExecuteQueryDefinitionOptionsInput(filter_labels=[], group_labels=[])
        time_range = (
            QueryTimeRangeInputDTO(
                start=datetime(2026, 1, 1, tzinfo=UTC),
                end=datetime(2026, 1, 2, tzinfo=UTC),
                step="60s",
            )
            if self.over_a_range
            else None
        )
        with ActingAs(laid.caller):
            return await adapter.execute_preset(
                wanted, options, time_window=self.time_window, time_range=time_range
            )


@dataclass(frozen=True)
class TheSuperadminRunsItWithoutARange(
    Scenario[TestSeedingSession, APresetAndACaller, PrometheusQueryPresetAdapter, Result]
):
    @override
    def summary(self) -> str:
        return "running-a-preset-without-a-range-is-an-instant-query-carrying-the-asked-window"

    @override
    def describe(self) -> str:
        return Says(
            "시간 창이 없는 프리셋을 superadmin 이 시간 창을 지정하고 조회 구간 없이 실행하면, "
            "순간 질의로 응답하고 모의 서버가 받은 질의에 요청의 시간 창이 들어 있습니다",
            english=(
                "when the superadmin runs a preset with no time window, giving a time window "
                "and no query range, it answers with an instant query and the query the mock "
                "server received carries the requested time window"
            ),
        )

    @override
    def given(self) -> Given[TestSeedingSession, APresetAndACaller]:
        return APresetAndSomeone(role=UserRole.SUPERADMIN)

    @override
    def when(self) -> When[APresetAndACaller, PrometheusQueryPresetAdapter, Result]:
        return Executing(time_window=ASKED_WINDOW)

    @override
    def then(self) -> Then[APresetAndACaller, Result]:
        return TheQueryAnswered(query="avg by () (rate(container_cpu_seconds_total{}[30s]))")


@dataclass(frozen=True)
class RunningOverARangeIsARangeQuery(
    Scenario[TestSeedingSession, APresetAndACaller, PrometheusQueryPresetAdapter, Result]
):
    @override
    def summary(self) -> str:
        return "running-a-preset-over-a-range-is-a-range-query"

    @override
    def describe(self) -> str:
        return Says(
            "superadmin 이 시작, 끝, 간격을 지정해 실행하면, 모의 서버가 범위 질의로 응답합니다",
            english=(
                "when the superadmin runs a preset giving a start, an end and a step, the "
                "mock server answers with a range query"
            ),
        )

    @override
    def given(self) -> Given[TestSeedingSession, APresetAndACaller]:
        return APresetAndSomeone(role=UserRole.SUPERADMIN, time_window=PRESET_WINDOW)

    @override
    def when(self) -> When[APresetAndACaller, PrometheusQueryPresetAdapter, Result]:
        return Executing(over_a_range=True)

    @override
    def then(self) -> Then[APresetAndACaller, Result]:
        return TheQueryAnswered(
            query="avg by () (rate(container_cpu_seconds_total{}[1h]))", result_type=RANGE
        )


@dataclass(frozen=True)
class PrometheusRefusingTheQueryIsPassedOn(
    Scenario[TestSeedingSession, APresetAndACaller, PrometheusQueryPresetAdapter, Result]
):
    @override
    def summary(self) -> str:
        return "a-query-prometheus-refuses-is-refused-as-a-failed-metric-read"

    @override
    def describe(self) -> str:
        return Says(
            "라벨 없이는 빈 질의로 렌더되는 프리셋을 superadmin 이 라벨 없이 실행하면, "
            "Prometheus 가 그 질의를 거부하고 그 거부가 지표를 얻지 못했다는 이유로 그대로 "
            "전파됩니다",
            english=(
                "when the superadmin runs without labels a preset that renders an empty query "
                "without them, Prometheus rejects the query and that rejection propagates as "
                "a failure to get the metric"
            ),
        )

    @override
    def given(self) -> Given[TestSeedingSession, APresetAndACaller]:
        return APresetAndSomeone(role=UserRole.SUPERADMIN, query_template=EMPTY_WITHOUT_LABELS)

    @override
    def when(self) -> When[APresetAndACaller, PrometheusQueryPresetAdapter, Result]:
        return Executing()

    @override
    def then(self) -> Then[APresetAndACaller, Result]:
        return TheCallIsRefused(FailedToGetMetric)


@dataclass(frozen=True)
class AMonitorRunsToo(
    Scenario[TestSeedingSession, APresetAndACaller, PrometheusQueryPresetAdapter, Result]
):
    @override
    def summary(self) -> str:
        return "the-monitor-role-runs-a-preset"

    @override
    def describe(self) -> str:
        return Says(
            "모니터 역할이 프리셋을 실행하면, 모의 서버가 응답한 결과가 반환됩니다. superadmin "
            "검사는 읽기에 대해서만 모니터를 허용합니다",
            english=(
                "when the monitor role runs a preset, the result the mock server answered "
                "comes back. The superadmin check allows the monitor only for reads"
            ),
        )

    @override
    def given(self) -> Given[TestSeedingSession, APresetAndACaller]:
        return APresetAndSomeone(role=UserRole.MONITOR, time_window=PRESET_WINDOW)

    @override
    def when(self) -> When[APresetAndACaller, PrometheusQueryPresetAdapter, Result]:
        return Executing()

    @override
    def then(self) -> Then[APresetAndACaller, Result]:
        return TheQueryAnswered(query="avg by () (rate(container_cpu_seconds_total{}[1h]))")


@dataclass(frozen=True)
class APlainUserMayNotRun(
    Scenario[TestSeedingSession, APresetAndACaller, PrometheusQueryPresetAdapter, Result]
):
    @override
    def summary(self) -> str:
        return "a-user-who-can-read-presets-may-not-run-one"

    @override
    def describe(self) -> str:
        return Says(
            "프리셋을 읽을 수 있는 일반 사용자가 프리셋을 실행하면, 역할 부족으로 거부됩니다. "
            "질의가 다른 사용자의 지표도 읽기 때문입니다",
            english=(
                "when a user who can read presets runs one, it is rejected for lack of role, "
                "because the query also reads the series of other users"
            ),
        )

    @override
    def given(self) -> Given[TestSeedingSession, APresetAndACaller]:
        return APresetAndSomeone()

    @override
    def when(self) -> When[APresetAndACaller, PrometheusQueryPresetAdapter, Result]:
        return Executing()

    @override
    def then(self) -> Then[APresetAndACaller, Result]:
        return TheCallIsRefused(InsufficientPrivilege)


@dataclass(frozen=True)
class EnforcementOffStillRefusesAPlainUser(
    Scenario[TestSeedingSession, APresetAndACaller, PrometheusQueryPresetAdapter, Result],
    Configured,
):
    @override
    def summary(self) -> str:
        return "turning-enforcement-off-still-refuses-a-user-running-a-preset"

    @override
    def describe(self) -> str:
        return Says(
            "권한 검사를 꺼도 일반 사용자의 프리셋 실행은 역할 부족으로 거부됩니다. 권한 검사를 "
            "끄면 superadmin 과 모니터 역할만 통과합니다",
            english=(
                "even with the permission check off, a user running a preset is rejected for "
                "lack of role. With the check off, only the superadmin and the monitor role pass"
            ),
        )

    @override
    def config(self) -> Mapping[str, Any]:
        return {ENFORCEMENT: False}

    @override
    def given(self) -> Given[TestSeedingSession, APresetAndACaller]:
        return APresetAndSomeone(time_window=PRESET_WINDOW)

    @override
    def when(self) -> When[APresetAndACaller, PrometheusQueryPresetAdapter, Result]:
        return Executing()

    @override
    def then(self) -> Then[APresetAndACaller, Result]:
        return TheCallIsRefused(InsufficientPrivilege)


@dataclass(frozen=True)
class AnUnknownIdIsRefusedAsRoleForAPlainUser(
    Scenario[TestSeedingSession, APresetAndACaller, PrometheusQueryPresetAdapter, Result]
):
    @override
    def summary(self) -> str:
        return "running-an-id-nothing-answers-to-is-refused-as-role-for-a-plain-user"

    @override
    def describe(self) -> str:
        return Says(
            "일반 사용자가 존재하지 않는 id 로 실행하면, 대상 없음이 아니라 역할 부족으로 "
            "거부됩니다. 역할 검사가 프리셋을 읽기 전에 거부하기 때문입니다",
            english=(
                "when a user runs an id that does not exist, it is rejected for lack of role "
                "rather than as not found, because the role check refuses before the preset "
                "is read"
            ),
        )

    @override
    def given(self) -> Given[TestSeedingSession, APresetAndACaller]:
        return APresetAndSomeone()

    @override
    def when(self) -> When[APresetAndACaller, PrometheusQueryPresetAdapter, Result]:
        return Executing(other=uuid4())

    @override
    def then(self) -> Then[APresetAndACaller, Result]:
        return TheCallIsRefused(InsufficientPrivilege)


@dataclass(frozen=True)
class AnUnknownIdIsNotFoundForASuperadmin(
    Scenario[TestSeedingSession, APresetAndACaller, PrometheusQueryPresetAdapter, Result]
):
    @override
    def summary(self) -> str:
        return "running-an-id-nothing-answers-to-is-not-found-for-a-superadmin"

    @override
    def describe(self) -> str:
        return Says(
            "superadmin 이 존재하지 않는 id 로 실행하면, 대상을 찾을 수 없다는 이유로 거부됩니다. "
            "실행은 서비스가 프리셋을 직접 읽어서 발생시키는 오류라 수정과 삭제의 대상 없음과 "
            "종류가 다릅니다",
            english=(
                "when the superadmin runs an id that does not exist, it is rejected because "
                "the target is not found. Run raises this error by reading the preset "
                "directly in the service, so it differs in kind from the not-found of edit "
                "and delete"
            ),
        )

    @override
    def given(self) -> Given[TestSeedingSession, APresetAndACaller]:
        return APresetAndSomeone(role=UserRole.SUPERADMIN)

    @override
    def when(self) -> When[APresetAndACaller, PrometheusQueryPresetAdapter, Result]:
        return Executing(other=uuid4())

    @override
    def then(self) -> Then[APresetAndACaller, Result]:
        return TheCallIsRefused(PrometheusQueryPresetNotFound)


SCENARIOS: list[ExecutingStep] = [
    TheSuperadminRunsItWithoutARange(),
    RunningOverARangeIsARangeQuery(),
    PrometheusRefusingTheQueryIsPassedOn(),
    AMonitorRunsToo(),
    APlainUserMayNotRun(),
    EnforcementOffStillRefusesAPlainUser(),
    AnUnknownIdIsRefusedAsRoleForAPlainUser(),
    AnUnknownIdIsNotFoundForASuperadmin(),
]


@pytest.mark.parametrize("scenario", SCENARIOS, ids=lambda s: s.summary())
async def test_executing(
    scenario: ExecutingStep, adapter: PrometheusQueryPresetAdapter, engine: ExtendedAsyncSAEngine
) -> None:
    await run_scenario(scenario, adapter, engine)
