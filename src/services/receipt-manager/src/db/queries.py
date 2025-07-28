import dependencies
from db.tables.receipts import Receipt
from sqlalchemy.ext.asyncio import (  # type: ignore[attr-defined]
    AsyncSession,
    async_sessionmaker,
)


async def post_receipt(
    receipt: Receipt,
    session_maker: async_sessionmaker[AsyncSession] = dependencies.database_session_maker,
) -> None:
    async with session_maker() as session:
        async with session.begin():
            session.add(receipt)
