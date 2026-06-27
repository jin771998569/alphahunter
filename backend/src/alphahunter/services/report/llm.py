"""LLM 报告生成 service（模板版，不调真 LLM）。

ARCHITECTURE.md §6.4：复用 stock-investment-advisor / stock-financial-analysis skill。
本阶段：模板报告（拼接数据 -> Markdown 段落），不调 LLM（避免 LLM API 依赖）。
Phase 10 上线时换 stock-* skill prompt。
"""
from __future__ import annotations

from dataclasses import dataclass
from datetime import date

from alphahunter.models import Stock
from alphahunter.services.fundamental.summary import get_latest_financial_summary


@dataclass(frozen=True)
class StockReport:
    ts_code: str
    name: str
    industry: str | None
    generated_at: date
    sections: dict[str, str]  # section_name -> markdown text

    def to_markdown(self) -> str:
        parts: list[str] = []
        parts.append(f"# {self.name} ({self.ts_code}) · 投研报告")
        parts.append("")
        parts.append(f"**行业**：{self.industry or '—'}  ")
        parts.append(f"**生成日期**：{self.generated_at.isoformat()}  ")
        parts.append("")
        for name, body in self.sections.items():
            parts.append(f"## {name}\n")
            parts.append(body)
            parts.append("")
        return "\n".join(parts)


async def generate_report(
    stock: Stock, session, *, include_financial: bool = True
) -> StockReport:
    """拼装单股投研报告。"""
    sections: dict[str, str] = {}

    sections["公司概况"] = (
        f"- 股票代码：{stock.ts_code}\n"
        f"- 股票名称：{stock.name}\n"
        f"- 所属行业：{stock.industry or '—'}\n"
        f"- 上市市场：{stock.market}\n"
        f"- 是否在市：{'是' if stock.is_active else '否'}"
    )

    if include_financial:
        summary = await get_latest_financial_summary(stock.ts_code, session)
        if summary is not None:
            sections["最近一期财务"] = _format_financial_section(summary)
        else:
            sections["最近一期财务"] = "_暂无财务数据。_"

    sections["投资风险"] = (
        "- 本报告仅供研究参考，不构成投资建议。\n"
        "- 历史数据不代表未来表现，AI 预测存在不确定性。\n"
        "- 实盘操作请结合个人风险承受能力 + 行业周期 + 宏观环境。"
    )

    sections["技术分析建议"] = (
        "- 关注 MA5 / MA10 / MA20 排列\n"
        "- 关注 MACD 金叉 / 死叉\n"
        "- KDJ 超买（>80）/超卖（<20）\n"
        "- BOLL 突破上轨/跌破下轨\n"
        "（具体指标请查询 /stocks/{ts_code}/signals）"
    )

    return StockReport(
        ts_code=stock.ts_code,
        name=stock.name,
        industry=stock.industry,
        generated_at=date.today(),
        sections=sections,
    )


def _format_financial_section(summary) -> str:
    """格式化财务摘要为 Markdown。"""
    lines: list[str] = []
    lines.append(f"**报告期**：{summary.report_date.isoformat()}\n")

    if summary.indicator:
        ind = summary.indicator
        lines.append("**关键指标**：")
        for k, v in ind.items():
            if v is not None:
                lines.append(f"- {k}: {float(v):.4f}")

    if summary.income:
        lines.append("\n**利润表**：")
        for k in ("total_revenue", "net_profit", "np_parent", "eps"):
            v = summary.income.get(k)
            if v is not None:
                lines.append(f"- {k}: {float(v):.2f}")

    if summary.balance:
        lines.append("\n**资产负债表**：")
        for k in ("total_assets", "total_liab", "total_equity"):
            v = summary.balance.get(k)
            if v is not None:
                lines.append(f"- {k}: {float(v):.2f}")

    if summary.cashflow:
        lines.append("\n**现金流**：")
        for k in ("cfo", "cfi", "cff"):
            v = summary.cashflow.get(k)
            if v is not None:
                lines.append(f"- {k}: {float(v):.2f}")

    return "\n".join(lines)
