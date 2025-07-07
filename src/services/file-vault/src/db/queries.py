from sqlalchemy.ext.asyncio import create_async_engine
from sqlalchemy import text, select
from db.tables.files import File
from db.engine import get_engine
from sqlalchemy.ext.asyncio import AsyncSession
from sqlalchemy.orm import sessionmaker
from sqlalchemy.future import select
from sqlalchemy import func
from datetime import datetime


def get_session() -> AsyncSession:
    return sessionmaker(get_engine(), class_=AsyncSession, expire_on_commit=False)()


async def get_file(id: int) -> File:
    engine = get_engine()
    async with engine.connect() as conn:
        result = (await conn.execute(select(File).where(File.id == id))).first()

    if result is None:
        raise ValueError(f"File with id {id} not found.")
    file = File(**dict(result._mapping))
    return file

async def get_files() -> list[File]:
    engine = get_engine()
    async with engine.connect() as conn:
        result = (await conn.execute(select(File))).all()

    if len(result) == 0:
        raise ValueError(f"Files not found.")
    
    files = []
    for r in result:
        files.append(File(**dict(r._mapping)))
    return files


async def get_file_count() -> int:
    engine = get_engine()
    async with engine.connect() as conn:
        result = await conn.execute(select(func.count(File.id)))
        count = result.scalar()
    return count


async def get_file_count_by_product(product_id: str) -> int:
    engine = get_engine()
    async with engine.connect() as conn:
        result = await conn.execute(
            select(func.count(File.id)).where(File.product_id == product_id)
        )
        count = result.scalar_one()
    return count
