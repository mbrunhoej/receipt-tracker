from sqlalchemy.ext.asyncio import create_async_engine
from sqlalchemy import select, delete
from db.tables.files import File
from db.engine import get_engine
from sqlalchemy.ext.asyncio import AsyncSession
from sqlalchemy.orm import sessionmaker
from sqlalchemy.future import select


def get_session() -> AsyncSession:
    return sessionmaker(get_engine(), class_=AsyncSession, expire_on_commit=False)()


async def get_file(id: int) -> File:
    engine = get_engine()
    async with engine.connect() as conn:
        result = (await conn.execute(select(File).where(File.id == id))).first() # type: ignore[arg-type]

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


async def delete_file(id: int) -> None:
    engine = get_engine()
    async with engine.connect() as conn:
        await conn.execute(delete(File).where(File.id == id)) # type: ignore[arg-type]
        await conn.commit()
