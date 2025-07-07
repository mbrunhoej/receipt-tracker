from sqlalchemy.ext.asyncio import create_async_engine, AsyncEngine
from sqlalchemy import text
import functools
import configuration
import logging
from functools import cache


@functools.cache
def _get_connection_string():
    user = configuration.database_username
    password = configuration.database_password
    address = configuration.database_address
    port = configuration.database_port
    return f"postgresql+asyncpg://{user}:{password}@{address}:{port}/postgres"

@cache
def get_engine(autocommit: bool = False) -> AsyncEngine:
    connection_string = _get_connection_string()
    logging.info(
        f"Creating engine with connection string: {connection_string.replace(configuration.database_password, '***')}"
    )
    if autocommit:
        return create_async_engine(
            connection_string,
            pool_size=5,
            max_overflow=10,
            pool_timeout=30,
            pool_recycle=1800,
            echo=False,
            # isolation_level="AUTOCOMMIT",
        )
    else:
        return create_async_engine(connection_string)
