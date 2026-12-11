import dataclasses
import datetime
import enum
import json
import uuid
from typing import Any, Protocol, override


class ExtendedJSONEncoder(json.JSONEncoder):
    @override
    def default(self, o: Any) -> Any:
        if isinstance(o, uuid.UUID):
            return str(o)
        if isinstance(o, datetime.datetime):
            return o.isoformat()
        return super().default(o)


def _datetime_uuid_enum_dataclass_to_json(o: Any) -> Any:
    if isinstance(o, (datetime.date, datetime.time)):
        return o.isoformat()
    if isinstance(o, uuid.UUID):
        return str(o)
    if isinstance(o, enum.Enum):
        return o.value
    if dataclasses.is_dataclass(o) and not isinstance(o, type):
        return {
            field.name: getattr(o, field.name)
            for field in dataclasses.fields(o)
            if not field.name.startswith("_")
        }
    raise TypeError(f"Object of type {type(o).__name__} is not JSON serializable")


def load_json(s: bytes | bytearray | memoryview | str) -> Any:
    """
    Loads a JSON string into a Python object.
    """
    if isinstance(s, memoryview):
        return json.loads(s.tobytes())
    return json.loads(s)


class AsyncReader(Protocol):
    async def read(self) -> bytes:
        pass


async def read_json(reader: AsyncReader) -> Any:
    """
    Reads a JSON body from an asynchronous reader.
    """
    data = await reader.read()
    return load_json(data)


def dump_json_str(obj: Any) -> str:
    """
    Dumps the given object into a JSON string.
    """
    return json.dumps(
        obj,
        default=_datetime_uuid_enum_dataclass_to_json,
        ensure_ascii=False,
        separators=(",", ":"),
    )


def dump_json(obj: Any) -> bytes:
    """
    Dumps the given object into a JSON bytes.
    """
    return dump_json_str(obj).encode("utf-8")


def pretty_json_str(obj: Any) -> str:
    """
    Dumps the given object into a pretty JSON string.
    """
    return json.dumps(
        obj, default=_datetime_uuid_enum_dataclass_to_json, ensure_ascii=False, indent=2
    )


def pretty_json(obj: Any) -> bytes:
    """ "
    Dumps the given object into a pretty JSON bytes.
    """
    return pretty_json_str(obj).encode("utf-8")
