"""健康检查 / 元信息端点。"""
from __future__ import annotations

from fastapi import APIRouter

from alphahunter import __version__
from alphahunter.config import settings

router = APIRouter()


@router.get("/health", summary="健康检查")
async def health() -> dict[str, str]:
    """返回服务运行状态、版本与运行环境。"""
    return {
        "status": "ok",
        "version": __version__,
        "environment": settings.environment,
    }
