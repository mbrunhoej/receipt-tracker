from sqlalchemy.ext.asyncio import AsyncEngine, AsyncSession
from sqlalchemy import select, delete
from sqlalchemy.ext.asyncio import async_sessionmaker
from db.tables.files import File
import dependencies

# Create a sessionmaker bound to your engine
SessionLocal = async_sessionmaker(
    bind=dependencies.database_engine, expire_on_commit=False
)


async def get_file(id: int, engine: AsyncEngine = dependencies.database_engine) -> File:
    async with SessionLocal() as session:
        result = await session.execute(select(File).where(File.id == id))  # type: ignore[arg-type]
        file = result.scalars().first()

    if file is None:
        raise ValueError(f"File with id {id} not found.")
    return file


async def get_files(engine: AsyncEngine = dependencies.database_engine) -> list[File]:
    async with SessionLocal() as session:
        result = await session.execute(select(File))
        files = result.scalars().all()

    if not files:
        raise ValueError("Files not found.")
    return [file for file in files]


async def insert_file(
    file: File, engine: AsyncEngine = dependencies.database_engine
) -> None:
    async with SessionLocal() as session:
        async with session.begin():
            session.add(file)
        # commit is automatic after session.begin() context


async def delete_file(
    id: int, engine: AsyncEngine = dependencies.database_engine
) -> None:
    async with SessionLocal() as session:
        async with session.begin():
            await session.execute(delete(File).where(File.id == id))  # type: ignore[arg-type]
