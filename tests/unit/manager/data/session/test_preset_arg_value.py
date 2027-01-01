import pytest

from ai.backend.manager.data.session.creation import ResolvedPresetValues


@pytest.mark.parametrize(
    ("value", "expected"),
    [
        ("""'{"enable_thinking": false}'""", '{"enable_thinking": false}'),
        (
            """--default-chat-template-kwargs '{"enable_thinking": false}'""",
            '{"enable_thinking": false}',
        ),
        (
            """--default-chat-template-kwargs='{"enable_thinking": false}'""",
            '{"enable_thinking": false}',
        ),
        ('"My Custom Model"', "My Custom Model"),
        ("'\"x\"'", '"x"'),
        ('{"enable_thinking": false}', '{"enable_thinking": false}'),
        ("Kim's model", "Kim's model"),
        ("{{ messages[0]['content'] }}", "{{ messages[0]['content'] }}"),
        ('"a" "b"', '"a" "b"'),
        ("'unclosed", "'unclosed"),
        (""" '{"enable_thinking": false}'\n""", '{"enable_thinking": false}'),
        (" My Custom Model\n", " My Custom Model\n"),
    ],
)
def test_unquote_arg(value: str, expected: str) -> None:
    assert ResolvedPresetValues.unquote_arg("--default-chat-template-kwargs", value) == expected
