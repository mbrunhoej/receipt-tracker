import configuration
from sqlalchemy.ext.asyncio import async_sessionmaker  # type: ignore[attr-defined]

import common

database_engine = engine = common.database.create_engine(
    user=configuration.database_username,
    password=configuration.database_password,
    address=configuration.database_address,
    port=configuration.database_port,
    pool_size=5,
    database=configuration.database_name,
)
database_session_maker = async_sessionmaker(bind=database_engine, expire_on_commit=False)
