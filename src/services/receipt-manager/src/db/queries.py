from sqlalchemy.ext.asyncio import create_async_engine
from sqlalchemy import text, select
from db.tables.files import File
from db.engine import get_engine
from sqlalchemy.ext.asyncio import AsyncSession
from sqlalchemy.orm import sessionmaker
from sqlalchemy.future import select
from sqlalchemy import func


def get_session() -> AsyncSession:
    return sessionmaker(get_engine(), class_=AsyncSession, expire_on_commit=False)()
