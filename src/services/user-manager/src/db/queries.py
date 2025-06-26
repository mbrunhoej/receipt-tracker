from db.engine import get_engine
from db.tables.users import User
from sqlalchemy import func, select, text
from sqlalchemy.ext.asyncio import AsyncSession, create_async_engine
from sqlalchemy.future import select
from sqlalchemy.orm import sessionmaker
import logging


def get_session() -> AsyncSession:
    return sessionmaker(get_engine(), class_=AsyncSession, expire_on_commit=False)()


async def get_user_count():
    engine = get_engine()
    async with engine.connect() as conn:
        result = await conn.execute(select(func.count(User.id)))
        count = result.scalar()
    return count


async def insert_user(username: str, password_hash: str) -> User:
    async with get_session() as session:
        user = User(username=username, password_hash=password_hash)
        try:
            session.add(user)
            logging.debug(f"User {username} added.")
            await session.commit()
        except Exception as e:
            print(f"Error inserting user: {e}")
            await session.rollback()
            raise

        # await session.refresh(user)
        return user


async def get_user_from_database(username: str) -> User:
    async with get_session() as session:
        result = await session.execute(
            select(User.id, User.username, User.password_hash).where(User.username == username)
        )
        data = result.scalar_one_or_none()
        if data is None:
            raise Exception(f"User {username} not found.")
        logging.debug(
            f"User {username} found, fetched data: {data}."
        )
        return data
