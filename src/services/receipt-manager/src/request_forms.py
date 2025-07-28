from typing import Annotated

from fastapi import Form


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
