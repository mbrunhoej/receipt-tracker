from db.engine import get_engine
from sqlalchemy.ext.asyncio import AsyncSession
from sqlalchemy.orm import sessionmaker


def get_session() -> AsyncSession:
    return sessionmaker(get_engine(), class_=AsyncSession, expire_on_commit=False)()
