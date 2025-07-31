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


class ReceiptHeader:

    def __init__(
        self,
        *,
        name: Annotated[
            str,
            Form(),
        ],
        rightOfComplaintExpiration: Annotated[
            str | None,
            Form(),
        ],
        warrantyExpiration: Annotated[
            str | None,
            Form(),
        ],
        purchaseDate: Annotated[
            str | None,
            Form(),
        ],
        boughtAt: Annotated[
            str | None,
            Form(),
        ],
    ):
        self.name = name
        self.rightOfComplaintExpiration = rightOfComplaintExpiration
        self.warrantyExpiration = warrantyExpiration
        self.purchaseDate = purchaseDate
        self.boughtAt = boughtAt
