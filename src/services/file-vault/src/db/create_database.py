import logging

from sqlalchemy import text

import configuration
from db.engine import create_engine


async def create_database() -> None:
    engine = create_engine(autocommit=True)

    async with engine.begin() as conn:
        # Using text() to make the string executable
        query = text(
            f"SELECT 1 FROM pg_database WHERE datname='{configuration.database_name}'"
        )
        logging.info(f"Checking if database {configuration.database_name} exists")
        result = await conn.execute(query)
        exists = result.scalar() == 1
        logging.info(f"Database {configuration.database_name} exists: {exists}")

        if not exists:
            logging.info(f"Creating database {configuration.database_name}")
            query = text(f"CREATE DATABASE {configuration.database_name}")
            await conn.execute(query)

    await engine.dispose()
