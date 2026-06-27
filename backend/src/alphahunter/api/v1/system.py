"""Phase 9+10 API：报告 + 系统元信息 + 健康检查。"""
from __future__ import annotations

from datetime import UTC, datetime
from typing import Annotated

from fastapi import APIRouter, Depends, HTTPException, Query
from sqlalchemy import func, select
from sqlalchemy.ext.asyncio import AsyncSession

from alphahunter import __version__
from alphahunter.config import settings
from alphahunter.core.db import get_session
from alphahunter.models import (
    FinancialBalance,
    FinancialCashflow,
    FinancialIncome,
    FinancialIndicator,
    JobLog,
    KLineDaily,
    Prediction,
    Stock,
)
from alphahunter.services.report.llm import generate_report

router = APIRouter()


# ---------- 报告 ----------


@router.get("/report/{ts_code}", summary="生成单股投研报告（Markdown / JSON）")
async def get_report(
    ts_code: str,
    session: Annotated[AsyncSession, Depends(get_session)],
    format: str = Query("markdown", description="markdown / json"),
) -> dict:
    stock = (
        await session.execute(select(Stock).where(Stock.ts_code == ts_code))
    ).scalar_one_or_none()
    if stock is None:
        raise HTTPException(status_code=404, detail=f"stock not found: {ts_code}")

    report = await generate_report(stock, session)
    if format == "markdown":
        return {
            "ts_code": report.ts_code,
            "name": report.name,
            "industry": report.industry,
            "generated_at": report.generated_at.isoformat(),
            "markdown": report.to_markdown(),
        }
    return {
        "ts_code": report.ts_code,
        "name": report.name,
        "industry": report.industry,
        "generated_at": report.generated_at.isoformat(),
        "sections": report.sections,
    }


# ---------- 系统元信息 ----------


@router.get("/system/info", summary="系统元信息")
async def system_info() -> dict:
    return {
        "version": __version__,
        "environment": settings.environment,
        "debug": settings.debug,
        "log_level": settings.log_level,
        "now": datetime.now(UTC).isoformat(),
    }


@router.get("/system/health", summary="健康检查（详细）")
async def system_health(session: Annotated[AsyncSession, Depends(get_session)]) -> dict:
    """详细健康检查：DB / Redis / 数据表行数。"""
    checks: dict[str, dict] = {}
    overall_ok = True

    # DB check
    try:
        result = await session.execute(select(func.count()).select_from(Stock))
        stock_count = int(result.scalar_one())
        checks["database"] = {"status": "ok", "stock_count": stock_count}
    except Exception as e:  # noqa: BLE001
        checks["database"] = {"status": "fail", "error": str(e)}
        overall_ok = False

    # K 线 / 财务 / 任务日志行数
    for name, model in [
        ("kline_daily_count", KLineDaily),
        ("financial_income_count", FinancialIncome),
        ("financial_balance_count", FinancialBalance),
        ("financial_cashflow_count", FinancialCashflow),
        ("financial_indicator_count", FinancialIndicator),
        ("prediction_count", Prediction),
        ("job_log_count", JobLog),
    ]:
        try:
            result = await session.execute(select(func.count()).select_from(model))
            checks[name] = {"count": int(result.scalar_one())}
        except Exception as e:  # noqa: BLE001
            checks[name] = {"error": str(e)}

    return {
        "status": "ok" if overall_ok else "degraded",
        "version": __version__,
        "checks": checks,
    }
