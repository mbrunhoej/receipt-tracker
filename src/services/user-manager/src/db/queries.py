import logging

import dependencies
from db.tables.users import User
from sqlalchemy import func, select
from sqlalchemy.ext.asyncio import (  # type: ignore[attr-defined]
    AsyncSession,
    async_sessionmaker,
)
from sqlalchemy.future import select


async def get_user_count(
    session_maker: async_sessionmaker[AsyncSession] = dependencies.database_session_maker,
):
    async with session_maker() as session:
        result = await session.execute(select(func.count(User.id)))
        count = result.scalar()
    return count


async def insert_user(
    username: str,
    password_hash: str,
    session_maker: async_sessionmaker[AsyncSession] = dependencies.database_session_maker,
) -> User:
    async with session_maker() as session:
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


async def get_user_from_database(
    username: str,
    session_maker: async_sessionmaker[AsyncSession] = dependencies.database_session_maker,
) -> User:
    async with session_maker() as session:
        result = await session.execute(
            select(User.id, User.username, User.password_hash).where(User.username == username)
        )
        data = result.scalar_one_or_none()
        if data is None:
            raise Exception(f"User {username} not found.")
        logging.debug(f"User {username} found, fetched data: {data}.")
        return data
