"""自选股 + 投资组合 service。"""
from __future__ import annotations

import hashlib
import secrets
from dataclasses import dataclass
from datetime import date
from decimal import Decimal

from sqlalchemy import delete, select
from sqlalchemy.ext.asyncio import AsyncSession

from alphahunter.models import Portfolio, Position, User, Watchlist

# ---------- Password ----------


def hash_password(password: str) -> str:
    """简单 PBKDF2-ish 哈希（生产用 passlib / argon2）。"""
    salt = secrets.token_hex(16)
    h = hashlib.pbkdf2_hmac("sha256", password.encode(), salt.encode(), 100_000)
    return f"pbkdf2_sha256$100000${salt}${h.hex()}"


def verify_password(password: str, hashed: str) -> bool:
    try:
        algo, iter_s, salt, h_hex = hashed.split("$", 3)
        if algo != "pbkdf2_sha256":
            return False
        h = hashlib.pbkdf2_hmac(
            "sha256", password.encode(), salt.encode(), int(iter_s)
        )
        return h.hex() == h_hex
    except (ValueError, AttributeError):
        return False


# ---------- User ----------


@dataclass
class UserCreate:
    username: str
    password: str
    email: str | None = None


async def create_user(payload: UserCreate, session: AsyncSession) -> User:
    user = User(
        username=payload.username,
        email=payload.email,
        password_hash=hash_password(payload.password),
        is_active=1,
    )
    session.add(user)
    await session.commit()
    await session.refresh(user)
    return user


async def authenticate_user(
    username: str, password: str, session: AsyncSession
) -> User | None:
    user = (
        await session.execute(select(User).where(User.username == username))
    ).scalar_one_or_none()
    if user is None or user.is_active == 0:
        return None
    if not verify_password(password, user.password_hash):
        return None
    return user


# ---------- Watchlist ----------


async def add_to_watchlist(
    user_id: int, ts_code: str, session: AsyncSession, group_name: str = "default", note: str | None = None
) -> Watchlist:
    existing = (
        await session.execute(
            select(Watchlist).where(
                Watchlist.user_id == user_id,
                Watchlist.ts_code == ts_code,
                Watchlist.group_name == group_name,
            )
        )
    ).scalar_one_or_none()
    if existing is not None:
        return existing
    item = Watchlist(
        user_id=user_id,
        ts_code=ts_code,
        group_name=group_name,
        note=note,
    )
    session.add(item)
    await session.commit()
    await session.refresh(item)
    return item


async def remove_from_watchlist(
    user_id: int, ts_code: str, session: AsyncSession, group_name: str = "default"
) -> bool:
    result = await session.execute(
        delete(Watchlist).where(
            Watchlist.user_id == user_id,
            Watchlist.ts_code == ts_code,
            Watchlist.group_name == group_name,
        )
    )
    await session.commit()
    return result.rowcount > 0


async def list_watchlist(
    user_id: int, session: AsyncSession, group_name: str | None = None
) -> list[Watchlist]:
    stmt = select(Watchlist).where(Watchlist.user_id == user_id)
    if group_name is not None:
        stmt = stmt.where(Watchlist.group_name == group_name)
    stmt = stmt.order_by(Watchlist.group_name, Watchlist.sort_order, Watchlist.id)
    rows = (await session.execute(stmt)).scalars().all()
    return list(rows)


# ---------- Portfolio ----------


async def create_portfolio(
    user_id: int, name: str, session: AsyncSession, initial_cash: Decimal = Decimal("0")
) -> Portfolio:
    p = Portfolio(user_id=user_id, name=name, initial_cash=initial_cash)
    session.add(p)
    await session.commit()
    await session.refresh(p)
    return p


async def list_portfolios(user_id: int, session: AsyncSession) -> list[Portfolio]:
    rows = (
        await session.execute(
            select(Portfolio)
            .where(Portfolio.user_id == user_id)
            .order_by(Portfolio.id)
        )
    ).scalars().all()
    return list(rows)


async def add_position(
    portfolio_id: int,
    ts_code: str,
    shares: int,
    avg_cost: Decimal,
    session: AsyncSession,
    open_date: date | None = None,
) -> Position:
    pos = Position(
        portfolio_id=portfolio_id,
        ts_code=ts_code,
        shares=shares,
        avg_cost=avg_cost,
        open_date=open_date,
    )
    session.add(pos)
    await session.commit()
    await session.refresh(pos)
    return pos


async def list_positions(portfolio_id: int, session: AsyncSession) -> list[Position]:
    rows = (
        await session.execute(
            select(Position)
            .where(Position.portfolio_id == portfolio_id)
            .order_by(Position.ts_code)
        )
    ).scalars().all()
    return list(rows)


async def remove_position(
    portfolio_id: int, ts_code: str, session: AsyncSession
) -> bool:
    result = await session.execute(
        delete(Position).where(
            Position.portfolio_id == portfolio_id,
            Position.ts_code == ts_code,
        )
    )
    await session.commit()
    return result.rowcount > 0


__all__ = [
    "UserCreate",
    "create_user",
    "authenticate_user",
    "add_to_watchlist",
    "remove_from_watchlist",
    "list_watchlist",
    "create_portfolio",
    "list_portfolios",
    "add_position",
    "list_positions",
    "remove_position",
]
