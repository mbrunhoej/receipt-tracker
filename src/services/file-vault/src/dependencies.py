from db.engine import create_engine

database_engine = create_engine(autocommit=True, pool_size=5)

