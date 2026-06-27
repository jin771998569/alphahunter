"""alphahunter 业务异常基类。Phase 1 起扩展具体领域异常。"""
from __future__ import annotations


class AlphaHunterError(Exception):
    """alphahunter 业务异常根。"""

    code: str = "ALPHAHUNTER_ERROR"
    status_code: int = 500

    def __init__(self, message: str = "", *, code: str | None = None) -> None:
        super().__init__(message or self.__class__.__name__)
        if code is not None:
            self.code = code
