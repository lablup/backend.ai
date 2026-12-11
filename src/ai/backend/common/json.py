import datetime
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


def load_json(s: bytes | bytearray | str) -> Any:
    """
    Loads a JSON string into a Python object.
    """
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
    return json.dumps(obj, cls=ExtendedJSONEncoder)


def dump_json(obj: Any) -> bytes:
    """
    Dumps the given object into a JSON bytes.
    """
    return dump_json_str(obj).encode("utf-8")


def pretty_json_str(obj: Any) -> str:
    """
    Dumps the given object into a pretty JSON string.
    """
    return json.dumps(obj, ensure_ascii=False, indent=2)


def pretty_json(obj: Any) -> bytes:
    """ "
    Dumps the given object into a pretty JSON bytes.
    """
    return pretty_json_str(obj).encode("utf-8")
