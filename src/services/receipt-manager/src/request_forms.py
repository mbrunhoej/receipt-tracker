from typing import Annotated

from fastapi import Form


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
        ] = None,
        warrantyExpiration: Annotated[
            str | None,
            Form(),
        ] = None,
        purchaseDate: Annotated[
            str | None,
            Form(),
        ] = None,
        boughtAt: Annotated[
            str | None,
            Form(),
        ] = None,
    ):
        self.name = name
        self.rightOfComplaintExpiration = rightOfComplaintExpiration
        self.warrantyExpiration = warrantyExpiration
        self.purchaseDate = purchaseDate
        self.boughtAt = boughtAt
