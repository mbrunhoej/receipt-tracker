from sqlalchemy.ext.asyncio import create_async_engine, AsyncEngine
from sqlalchemy import text
import functools
import configuration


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
