import logging

import configuration
from sqlalchemy.ext.asyncio import AsyncEngine
from sqlmodel import SQLModel, text

import common


async def _create_tables(engine: AsyncEngine) -> None:
    async with engine.begin() as conn:
        await conn.run_sync(SQLModel.metadata.create_all)


async def _verify_tables(engine: AsyncEngine, tables: list[str]) -> dict[str, bool]:

    async with engine.connect() as conn:
        result = await conn.execute(
            text("SELECT table_name FROM information_schema.tables WHERE table_schema='public'")
        )
        existing_tables = {row[0] for row in result}

    return {table: table in existing_tables for table in tables}


async def ensure_tables():
    engine = common.database.create_engine(
        user=configuration.database_username,
        password=configuration.database_password,
        address=configuration.database_address,
        port=configuration.database_port,
        autocommit=True,
        database=configuration.database_name,
    )
    tables = SQLModel.metadata.tables.keys()
    table_status = await _verify_tables(engine, tables)
    if not all(table_status.values()):
        logging.debug("Tables are missing, creating them...")
        await _create_tables(engine)
        table_status = await _verify_tables(engine, tables)
        if not all(table_status.values()):
            logging.fatal("Failed to create all tables.")
            raise RuntimeError("Failed to create all tables.")
        else:
            logging.info("All tables created successfully.")
