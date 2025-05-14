import uvicorn
import asyncio
import api
import configuration
import logging
import configuration


async def initialize() -> None:
    logging.basicConfig(
        level=logging.DEBUG,
        format="%(asctime)s - %(name)s - %(levelname)s - %(message)s",
    )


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
