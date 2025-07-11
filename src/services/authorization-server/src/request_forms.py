from typing import Annotated

from fastapi import Form


class Login:

    def __init__(
        self,
        *,
        username: Annotated[
            str,
            Form(),
        ],
        password: Annotated[
            str,
            Form(),
        ],
    ):
        self.username = username
        self.password = password


class TokenHeader:

    def __init__(
        self,
        *,
        token: Annotated[
            str,
            Form(),
        ],
    ):
        self.token = token
