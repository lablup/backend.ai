import datetime
import enum
import json
import uuid
from dataclasses import dataclass

import pytest

from ai.backend.common.json import ExtendedJSONEncoder, dump_json_str, load_json, pretty_json_str


def test_encode() -> None:
    ret = json.dumps(
        {"x": uuid.UUID("78bd79c7-214b-4ec6-9a22-3461785bced6")},
        cls=ExtendedJSONEncoder,
    )
    assert '"78bd79c7-214b-4ec6-9a22-3461785bced6"' in ret
    ret = json.dumps(
        {
            "x": datetime.datetime(
                year=2000,
                month=1,
                day=1,
                hour=11,
                minute=30,
                second=22,
                tzinfo=datetime.UTC,
            )
        },
        cls=ExtendedJSONEncoder,
    )
    assert "2000-01-01T11:30:22+00:00" in ret


class _Color(enum.Enum):
    RED = "red"


@dataclass
class _Point:
    x: int
    _cache_key: str = "k"


@dataclass(frozen=True)
class _DumpCase:
    obj: object
    expected: str


class TestDumpJsonStr:
    @pytest.mark.parametrize(
        "case",
        [
            _DumpCase(obj={"a": [1, "한"]}, expected='{"a":[1,"한"]}'),
            _DumpCase(
                obj=datetime.datetime(2026, 1, 2, 3, 4, 5, tzinfo=datetime.UTC),
                expected='"2026-01-02T03:04:05+00:00"',
            ),
            _DumpCase(obj=datetime.date(2026, 1, 2), expected='"2026-01-02"'),
            _DumpCase(obj=datetime.time(3, 4, 5), expected='"03:04:05"'),
            _DumpCase(
                obj=uuid.UUID("78bd79c7-214b-4ec6-9a22-3461785bced6"),
                expected='"78bd79c7-214b-4ec6-9a22-3461785bced6"',
            ),
            _DumpCase(obj=_Color.RED, expected='"red"'),
            _DumpCase(obj=_Point(x=1), expected='{"x":1}'),
        ],
        ids=lambda case: type(case.obj).__name__,
    )
    def test_writes_compact_json(self, case: _DumpCase) -> None:
        assert dump_json_str(case.obj) == case.expected


class TestPrettyJsonStr:
    def test_indents_by_two_spaces(self) -> None:
        assert pretty_json_str({"a": [1]}) == '{\n  "a": [\n    1\n  ]\n}'


class TestLoadJson:
    def test_reads_a_memoryview(self) -> None:
        assert load_json(memoryview(b'{"a":1}')) == {"a": 1}
