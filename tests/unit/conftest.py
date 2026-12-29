import logging
from collections.abc import Iterator
from dataclasses import dataclass
from typing import Self

import pytest


@dataclass(frozen=True)
class _LoggerSettings:
    level: int
    propagate: bool
    handlers: tuple[logging.Handler, ...]
    disabled: bool

    @classmethod
    def read_from(cls, logger: logging.Logger) -> Self:
        return cls(
            level=logger.level,
            propagate=logger.propagate,
            handlers=tuple(logger.handlers),
            disabled=logger.disabled,
        )

    def apply_to(self, logger: logging.Logger) -> None:
        logger.setLevel(self.level)
        logger.propagate = self.propagate
        logger.handlers[:] = self.handlers
        logger.disabled = self.disabled


_SETTINGS_OF_A_NEW_LOGGER = _LoggerSettings(
    level=logging.NOTSET, propagate=True, handlers=(), disabled=False
)


@pytest.fixture(autouse=True)
def restored_logger_settings() -> Iterator[None]:
    """The ``dictConfig()`` of ``LocalLogger`` changes the loggers for the rest of the process."""
    root_logger = logging.getLogger()
    root_settings_before = _LoggerSettings.read_from(root_logger)
    settings_before = {
        name: _LoggerSettings.read_from(logger)
        for name, logger in logging.Logger.manager.loggerDict.items()
        if isinstance(logger, logging.Logger)
    }
    yield
    root_settings_before.apply_to(root_logger)
    for name, logger in list(logging.Logger.manager.loggerDict.items()):
        if isinstance(logger, logging.Logger):
            settings_before.get(name, _SETTINGS_OF_A_NEW_LOGGER).apply_to(logger)
