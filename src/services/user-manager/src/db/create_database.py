import logging

import configuration
from db.queries import get_engine
from sqlalchemy import text


async def create_database() -> None:
    engine = get_engine(autocommit=True)

    async with engine.begin() as conn:
        # Using text() to make the string executable
        query = text(
            f"SELECT 1 FROM pg_database WHERE datname='{configuration.database_name}'"
        )
        # query = text("DROP DATABASE file_vault")
        # query = text("DROP table IF EXISTS files")
        logging.info(f"Checking if database {configuration.database_name} exists")
        result = await conn.execute(query)
        exists = result.scalar() == 1
        logging.info(f"Database {configuration.database_name} exists: {exists}")

        if not exists:
            logging.info(f"Creating database {configuration.database_name}")
            query = text(f'CREATE DATABASE "{configuration.database_name}"')
            await conn.execute(query)

    await engine.dispose()
