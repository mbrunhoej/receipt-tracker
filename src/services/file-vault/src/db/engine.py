from sqlalchemy.ext.asyncio import create_async_engine, AsyncEngine
from sqlalchemy import text
import configuration
import logging
from functools import lru_cache


@lru_cache()
def _get_connection_string() -> str:
    user = configuration.database_username
    password = configuration.database_password
    address = configuration.database_address
    port = configuration.database_port
    return f"postgresql+asyncpg://{user}:{password}@{address}:{port}/postgres"


def create_engine(autocommit: bool = False, pool_size: int = 1) -> AsyncEngine:
    connection_string = _get_connection_string()
    logging.info(
        f"Creating engine with connection string: {connection_string.replace(configuration.database_password, '***')}"
    )
    engine_args = {
        "pool_size": pool_size,
        "max_overflow": 10,
        "pool_timeout": 30,
        "pool_recycle": 1800,
        "echo": False,
    }

    if autocommit:
        engine_args["isolation_level"] = "AUTOCOMMIT"

    return create_async_engine(connection_string, **engine_args)
