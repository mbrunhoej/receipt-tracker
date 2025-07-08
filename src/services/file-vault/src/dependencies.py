from sqlalchemy.ext.asyncio import async_sessionmaker

from db.engine import create_engine

database_engine = create_engine(autocommit=True, pool_size=5)
database_session_maker = async_sessionmaker(
    bind=database_engine, expire_on_commit=False
)