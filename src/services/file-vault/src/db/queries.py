import dependencies
from db.tables.files import File
from sqlalchemy import delete, select
from sqlalchemy.ext.asyncio import AsyncSession, async_sessionmaker


async def get_file(
    id: int,
    session_maker: async_sessionmaker[AsyncSession] = dependencies.database_session_maker,
) -> File:
    async with session_maker() as session:
        result = await session.execute(select(File).where(File.id == id))  # type: ignore[arg-type]
        file = result.scalars().first()

    if file is None:
        raise ValueError(f"File with id {id} not found.")
    return file


async def get_files(
    session_maker: async_sessionmaker[AsyncSession] = dependencies.database_session_maker,
) -> list[File]:
    async with session_maker() as session:
        result = await session.execute(select(File))
        files = result.scalars().all()

    if not files:
        raise ValueError("Files not found.")
    return [file for file in files]


async def insert_file(
    file: File,
    session_maker: async_sessionmaker[AsyncSession] = dependencies.database_session_maker,
) -> None:
    async with session_maker() as session:
        async with session.begin():
            session.add(file)
        # commit is automatic after session.begin() context


async def delete_file(
    id: int,
    session_maker: async_sessionmaker[AsyncSession] = dependencies.database_session_maker,
) -> None:
    async with session_maker() as session:
        async with session.begin():
            await session.execute(delete(File).where(File.id == id))  # type: ignore[arg-type]
