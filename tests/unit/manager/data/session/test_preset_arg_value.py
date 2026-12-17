import pytest

from ai.backend.manager.data.session.creation import ResolvedPresetValues

KEY = "--default-chat-template-kwargs"
JSON = '{"enable_thinking": false}'


@pytest.mark.parametrize(
    ("value", "expected"),
    [
        (f"'{JSON}'", JSON),
        (f"{KEY} '{JSON}'", JSON),
        (f"{KEY}='{JSON}'", JSON),
        ('"My Custom Model"', "My Custom Model"),
        ("'\"x\"'", '"x"'),
        (JSON, JSON),
        ("Kim's model", "Kim's model"),
        ("{{ messages[0]['content'] }}", "{{ messages[0]['content'] }}"),
        ('"a" "b"', '"a" "b"'),
        ("'unclosed", "'unclosed"),
    ],
)
def test_unquote_arg(value: str, expected: str) -> None:
    assert ResolvedPresetValues.unquote_arg(KEY, value) == expected
