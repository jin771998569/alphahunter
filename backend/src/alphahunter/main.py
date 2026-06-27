"""alphahunter 后端 FastAPI 入口。"""
from __future__ import annotations

from collections.abc import AsyncIterator
from contextlib import asynccontextmanager

from fastapi import FastAPI
from fastapi.middleware.cors import CORSMiddleware
from loguru import logger

from alphahunter import __version__
from alphahunter.api.v1.analysis import router as analysis_router
from alphahunter.api.v1.forecast import router as forecast_router
from alphahunter.api.v1.fundamental import fundamental_router, industry_router
from alphahunter.api.v1.health import router as health_router
from alphahunter.api.v1.market import router as market_router
from alphahunter.api.v1.stocks import router as stocks_router
from alphahunter.api.v1.system import router as system_router
from alphahunter.api.v1.user import router as user_router
from alphahunter.api.ws.market import router as ws_market_router
from alphahunter.config import settings
from alphahunter.core.logging import setup_logging
from alphahunter.core.redis import close_redis


@asynccontextmanager
async def lifespan(_: FastAPI) -> AsyncIterator[None]:
    """应用生命周期：启动 / 关闭钩子。"""
    logger.info(
        "alphahunter started | env={} version={}",
        settings.environment,
        __version__,
    )
    yield
    await close_redis()
    logger.info("alphahunter shutting down")


def create_app() -> FastAPI:
    """组装 FastAPI 应用实例。"""
    setup_logging()

    app = FastAPI(
        title="alphahunter",
        description="个人量化研究 + 投研辅助系统",
        version=__version__,
        docs_url="/docs",
        redoc_url="/redoc",
        openapi_url="/openapi.json",
        lifespan=lifespan,
    )

    app.add_middleware(
        CORSMiddleware,
        allow_origins=settings.cors_origins,
        allow_credentials=True,
        allow_methods=["*"],
        allow_headers=["*"],
    )

    app.include_router(health_router, prefix="/api/v1", tags=["health"])
    app.include_router(system_router, prefix="/api/v1", tags=["system"])
    app.include_router(market_router, prefix="/api/v1/market", tags=["market"])
    app.include_router(stocks_router, prefix="/api/v1/stocks", tags=["stocks"])
    app.include_router(analysis_router, prefix="/api/v1/stocks", tags=["analysis"])
    app.include_router(fundamental_router, prefix="/api/v1/stocks", tags=["fundamental"])
    app.include_router(industry_router, prefix="/api/v1/industry", tags=["industry"])
    app.include_router(forecast_router, prefix="/api/v1/forecast", tags=["forecast"])
    app.include_router(user_router, prefix="/api/v1", tags=["user"])
    app.include_router(ws_market_router, tags=["ws"])

    return app


app = create_app()

