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
        logging.debug(f"Inserting user {username} with hashed password.")
        user = User(username=username, password_hash=password_hash)
        try:
            session.add(user)
            logging.debug(f"User {username} added.")
            await session.commit()
        except Exception as e:
            logging.error(f"Error inserting user: {e}")
            await session.rollback()
            raise
        return user


async def get_user_from_database(
    username: str,
    session_maker: async_sessionmaker[AsyncSession] = dependencies.database_session_maker,
) -> User:
    async with session_maker() as session:
        logging.debug(f"Retrieving user {username} from database.")
        result = await session.execute(select(User).where(User.username == username))
        data = result.scalar_one_or_none()
        if data is None:
            raise Exception(f"User {username} not found.")
        logging.debug(f"User {username} found.")
        return {"id": data.id, "username": data.username, "password_hash": data.password_hash}
