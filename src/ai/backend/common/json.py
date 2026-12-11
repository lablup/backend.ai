import dataclasses
import datetime
import enum
import json
import math
import uuid
from typing import Any, Final, Protocol, override


class ExtendedJSONEncoder(json.JSONEncoder):
    @override
    def default(self, o: Any) -> Any:
        if isinstance(o, uuid.UUID):
            return str(o)
        if isinstance(o, datetime.datetime):
            return o.isoformat()
        return super().default(o)


class _DataclassEnumDatetimeUUIDEncoder(json.JSONEncoder):
    """Writes NaN and the infinities as ``null``. Construct it with ``allow_nan=False``."""

    @override
    def encode(self, o: Any) -> str:
        try:
            return super().encode(o)
        except ValueError:
            return super().encode(self._replace_non_finite_floats(o, set()))

    @override
    def default(self, o: Any) -> Any:
        if isinstance(o, (datetime.date, datetime.time)):
            return o.isoformat()
        if isinstance(o, uuid.UUID):
            return str(o)
        if isinstance(o, enum.Enum):
            return o.value
        if dataclasses.is_dataclass(o) and not isinstance(o, type):
            return self._public_dataclass_attributes(o)
        return super().default(o)

    def _public_dataclass_attributes(self, o: Any) -> dict[str, Any]:
        if "__slots__" in type(o).__dict__ or not hasattr(o, "__dict__"):
            field_names = (field.name for field in dataclasses.fields(o))
            return {name: getattr(o, name) for name in field_names if not name.startswith("_")}
        # The instance attributes rather than the fields: readers of this JSON already
        # get the cached property values.
        return {name: value for name, value in vars(o).items() if not name.startswith("_")}

    def _replace_non_finite_floats(self, o: Any, ids_on_path: set[int]) -> Any:
        if isinstance(o, float):
            return o if math.isfinite(o) else None
        if o is None or isinstance(o, (str, int)):
            return o
        if id(o) in ids_on_path:
            raise ValueError("Circular reference detected")
        ids_on_path.add(id(o))
        try:
            if isinstance(o, dict):
                return {
                    key: self._replace_non_finite_floats(value, ids_on_path)
                    for key, value in o.items()
                }
            if isinstance(o, (list, tuple)):
                return [self._replace_non_finite_floats(item, ids_on_path) for item in o]
            return self._replace_non_finite_floats(self.default(o), ids_on_path)
        finally:
            ids_on_path.discard(id(o))


_COMPACT_ENCODER: Final = _DataclassEnumDatetimeUUIDEncoder(
    ensure_ascii=False, allow_nan=False, separators=(",", ":")
)
_INDENTED_ENCODER: Final = _DataclassEnumDatetimeUUIDEncoder(
    ensure_ascii=False, allow_nan=False, indent=2, separators=(",", ": ")
)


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
    return _COMPACT_ENCODER.encode(obj)


def dump_json(obj: Any) -> bytes:
    """
    Dumps the given object into a JSON bytes.
    """
    return dump_json_str(obj).encode("utf-8")


def pretty_json_str(obj: Any) -> str:
    """
    Dumps the given object into a pretty JSON string.
    """
    return _INDENTED_ENCODER.encode(obj)


def pretty_json(obj: Any) -> bytes:
    """ "
    Dumps the given object into a pretty JSON bytes.
    """
    return pretty_json_str(obj).encode("utf-8")
