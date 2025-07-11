import functools
import logging

import configuration
from sqlalchemy.ext.asyncio import AsyncEngine, create_async_engine


@functools.cache
def _get_connection_string():
    user = configuration.database_username
    password = configuration.database_password
    address = configuration.database_address
    port = configuration.database_port
    return f"postgresql+asyncpg://{user}:{password}@{address}:{port}/postgres"


def get_engine(autocommit: bool = False) -> AsyncEngine:
    connection_string = _get_connection_string()
    logging.info(
        f"Creating engine with connection string: {connection_string.replace(configuration.database_password, '***')}"
    )
    if autocommit:
        return create_async_engine(
            connection_string,
            isolation_level="AUTOCOMMIT",
        )
    else:
        return create_async_engine(connection_string)
