import dependencies
from db.tables.receipts import Receipt
from sqlalchemy import func, select
from sqlalchemy.ext.asyncio import (  # type: ignore[attr-defined]
    AsyncSession,
    async_sessionmaker,
)


async def get_receipt_count(
    user_id: int,
    session_maker: async_sessionmaker[AsyncSession] = dependencies.database_session_maker,
) -> int:
    async with session_maker() as session:
        async with session.begin():
            print("user_id", user_id)
            result = await session.execute(
                select(func.count()).select_from(Receipt).where(Receipt.owner_id == user_id)
            )
            count = result.scalar_one()
            return count


async def get_receipts(
    user_id: int,
    start: int | None = None,
    amount: int | None = None,
    session_maker: async_sessionmaker[AsyncSession] = dependencies.database_session_maker,
) -> list[Receipt]:
    async with session_maker() as session:
        async with session.begin():
            query = select(Receipt).where(Receipt.owner_id == user_id).order_by(Receipt.id)

            if start is not None:
                query = query.offset(start)
            if amount is not None:
                query = query.limit(amount)

            result = (await session.execute(query)).scalars().all()
            return result


async def post_receipt(
    receipt: Receipt,
    session_maker: async_sessionmaker[AsyncSession] = dependencies.database_session_maker,
) -> None:
    async with session_maker() as session:
        async with session.begin():
            session.add(receipt)
