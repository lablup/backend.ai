from collections.abc import Callable

type Lint = Callable[[str, str], list[tuple[int, str]]]

ACTION_FILE = "src/ai/backend/manager/services/user_ssh_keypair/actions/search.py"

HEADER = """
    from collections.abc import Sequence
    from dataclasses import dataclass

    from ai.backend.manager.actions.v2.ops.base import OperationScopeOpsAction
"""


def _source(body: str) -> str:
    return HEADER + body


class TestScopeSearchTargetsRule:
    def test_user_ids_field_fails(self, lint: Lint) -> None:
        source = _source("""
    @dataclass(frozen=True)
    class ScopedSearchThingsAction(OperationScopeOpsAction[ThingRow, ThingData]):
        user_ids: Sequence[UserID]
        searcher: ThingSearcher
        targets: Sequence[UserThingTarget]
""")
        assert lint(ACTION_FILE, source) == [(9, "BAI104")]

    def test_missing_targets_fails_at_the_class(self, lint: Lint) -> None:
        source = _source("""
    @dataclass(frozen=True)
    class ScopedSearchThingsAction(OperationScopeOpsAction[ThingRow, ThingData]):
        searcher: ThingSearcher
""")
        assert lint(ACTION_FILE, source) == [(8, "BAI104")]

    def test_targets_element_not_a_target_fails(self, lint: Lint) -> None:
        source = _source("""
    @dataclass(frozen=True)
    class ScopedSearchThingsAction(OperationScopeOpsAction):
        targets: Sequence[UserThing]
        searcher: ThingSearcher
""")
        assert lint(ACTION_FILE, source) == [(8, "BAI104")]

    def test_attribute_base_is_checked(self, lint: Lint) -> None:
        source = _source("""
    @dataclass(frozen=True)
    class ScopedSearchThingsAction(base.OperationScopeOpsAction[ThingRow, ThingData]):
        owner: EntityIdentifier
        targets: Sequence[models.UserThingTarget]
""")
        assert lint(ACTION_FILE, source) == [(9, "BAI104")]

    def test_targets_and_searcher_pass(self, lint: Lint) -> None:
        source = _source("""
    @dataclass(frozen=True)
    class ScopedSearchThingsAction(OperationScopeOpsAction[ThingRow, ThingData]):
        targets: Sequence[UserThingTarget]
        searcher: ThingSearcher
""")
        assert lint(ACTION_FILE, source) == []

    def test_extra_plain_parameter_passes(self, lint: Lint) -> None:
        source = _source("""
    @dataclass(frozen=True)
    class ScopedSearchThingsAction(OperationScopeOpsAction[ThingRow, ThingData]):
        targets: Sequence[UserThingTarget]
        searcher: ThingSearcher
        include_hidden: bool
        label: str
""")
        assert lint(ACTION_FILE, source) == []

    def test_class_not_inheriting_the_base_passes(self, lint: Lint) -> None:
        source = _source("""
    @dataclass(frozen=True)
    class ScopedSearchThingsAction(ScopedSearchOpsAction[ThingRow, ThingData]):
        user_id: UserID
        searcher: ThingSearcher
""")
        assert lint(ACTION_FILE, source) == []

    def test_exempt_action_passes(self, lint: Lint) -> None:
        source = _source("""
    @dataclass(frozen=True)
    class SearchMyKeypairsAction(OperationScopeOpsAction[KeyPairRow, KeyPairData]):
        user_id: UserID
        searcher: KeyPairSearcher
""")
        path = "src/ai/backend/manager/services/user/actions/keypair_ops.py"
        assert lint(path, source) == []

    def test_exempt_name_in_another_file_fails(self, lint: Lint) -> None:
        source = _source("""
    @dataclass(frozen=True)
    class SearchMyKeypairsAction(OperationScopeOpsAction[KeyPairRow, KeyPairData]):
        user_id: UserID
        searcher: KeyPairSearcher
""")
        assert lint(ACTION_FILE, source) == [(9, "BAI104"), (8, "BAI104")]

    def test_outside_services_passes(self, lint: Lint) -> None:
        source = _source("""
    class ScopedSearchThingsAction(OperationScopeOpsAction[ThingRow, ThingData]):
        user_ids: Sequence[UserID]
""")
        assert lint("src/ai/backend/manager/actions/v2/ops/base.py", source) == []
