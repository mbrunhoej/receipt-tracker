import logging

logging.basicConfig(
    level=logging.DEBUG,
    format="%(asctime)s - %(name)s - %(levelname)s - %(message)s",
)

import asyncio

import api
import configuration
import uvicorn


async def initialize() -> None:
    logging.basicConfig(
        level=logging.DEBUG,
        format="%(asctime)s - %(name)s - %(levelname)s - %(message)s",
    )


async def main() -> None:
    config = uvicorn.Config(api.api, port=configuration.port, host="0.0.0.0", log_config=None)
    server = uvicorn.Server(config)

    await server.serve()


if __name__ == "__main__":
    try:
        asyncio.run(initialize())
        asyncio.run(main())
    except KeyboardInterrupt:
        pass
