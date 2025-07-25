import logging

from sqlalchemy.ext.asyncio import AsyncEngine, create_async_engine


def _generate_connection_string(
    user: str, password: str, address: str, port: int, database: str
) -> str:
    return f"postgresql+asyncpg://{user}:{password}@{address}:{port}/{database}"


def create_engine(
    user: str,
    password: str,
    address: str,
    port: int,
    autocommit: bool = False,
    pool_size: int = 1,
    database: str = "postgres",
) -> AsyncEngine:

    connection_string = _generate_connection_string(
        user=user, password=password, address=address, port=port, database=database
    )

    display_connection_string = connection_string
    if password != "postgres":
        display_connection_string.replace(password, "***")

    logging.info(f"Creating engine with connection string: {display_connection_string}")
    engine_args = {
        "pool_size": pool_size,
        "max_overflow": 10,
        "pool_timeout": 30,
        "pool_recycle": 1800,
        "echo": False,
    }

    if autocommit:
        engine_args["isolation_level"] = "AUTOCOMMIT"  # type: ignore

    return create_async_engine(connection_string, **engine_args)
