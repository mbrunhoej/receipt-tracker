import redis
import typing
import logging


class Cache:

    def __init__(
        self,
        address: str,
        username: str = "default",
        password: str = "default",
        port: int = 6379,
    ) -> None:
        self._address = address
        self._username = username
        self._password = password
        self._port = port
        self._connection: redis.Redis = redis.Redis()

    def connect(self) -> None:
        logging.debug(
            f"Connecting to Redis at {self._address}:{self._port} with username {self._username}."
        )
        connection = redis.Redis(
            host=self._address, port=self._port, decode_responses=True
        )
        self._connection = connection

    def test_connection(self) -> bool:
        try:
            self._connection.ping()
            return True
        except redis.ConnectionError:
            return False

    def set(
        self, token: str, key: str, value: typing.Any, expire: int | None = None
    ) -> None:
        self._connection.set(f"{token}:{key}", value)
        if expire:
            self._connection.expire(f"{token}:{key}", expire, gt=True)

    def get(self, token: str, key: str) -> typing.Any:
        return self._connection.get(f"{token}:{key}")
