import functools

import configuration
from sqlalchemy import text
from sqlalchemy.ext.asyncio import AsyncEngine, create_async_engine


@functools.cache
def _get_connection_string():
    user = configuration.database_user
    password = configuration.database_password
    address = configuration.database_address
    port = configuration.database_port
    return f"postgresql+asyncpg://{user}:{password}@{address}:{port}/postgres"


def get_engine(autocommit: bool = False) -> AsyncEngine:
    if autocommit:
        return create_async_engine(
            _get_connection_string(),
            isolation_level="AUTOCOMMIT",
        )
    else:
        return create_async_engine(_get_connection_string())
