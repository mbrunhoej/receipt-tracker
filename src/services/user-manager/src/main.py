import uvicorn
import asyncio
import api
import configuration
from db.create_database import create_database
import logging
from db.tables.ensure_tables import ensure_tables
import configuration



async def initialize() -> None:
    logging.basicConfig(
        level=logging.DEBUG,
        format="%(asctime)s - %(name)s - %(levelname)s - %(message)s",
    )
    await create_database()
    await ensure_tables()


async def main() -> None:
    config = uvicorn.Config(api.api, port=configuration.port, host="0.0.0.0")
    server = uvicorn.Server(config)

    await server.serve()


if __name__ == "__main__":
    try:
        asyncio.run(initialize())
        asyncio.run(main())
    except KeyboardInterrupt:
        pass
