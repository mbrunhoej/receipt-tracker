import logging
from datetime import datetime, timezone
from typing import Annotated

import configuration
import db.queries
import request_forms as rf
from db.tables.receipts import Receipt
from fastapi import Depends, FastAPI
from fastapi.middleware.cors import CORSMiddleware
from fastapi.responses import JSONResponse

import common

logging.info(f'Setting root path to "{configuration.root_path}"')
api = FastAPI(root_path=configuration.root_path, redirect_slashes=False)

origins = [
    "https://receipt-tracker.lan",
]

logging.info(f"Adding CORS middleware with origins: {origins}")

api.add_middleware(
    CORSMiddleware,
    allow_origins=origins,
    allow_credentials=True,
    allow_methods=["*"],
    allow_headers=["*"],
)


def _parse_date(value: str) -> datetime:
    """Read a form date as midnight UTC, because the columns store timezones."""
    return datetime.fromisoformat(value).replace(tzinfo=timezone.utc)


@api.get("/")
async def root() -> JSONResponse:
    return JSONResponse(
        content={
            "version": configuration.version,
            "root_path": configuration.root_path,
        }
    )


@api.get("/receipt/count")
async def get_receipt_count(
    token: Annotated[str, Depends(common.authentication.oauth2_scheme)],
) -> JSONResponse:
    try:
        user = common.authentication.validate_token(token, configuration.gatway_url)
        count = await db.queries.get_receipt_count(user.id)
        return JSONResponse(content={"status": "success", "count": count})
    except common.authentication.UnauthenticatedError:
        return JSONResponse(status_code=401, content={"error": "Unauthenticated"})


@api.get("/receipts")
async def get_receipts(
    token: Annotated[str, Depends(common.authentication.oauth2_scheme)],
    start: int | None = None,
    amount: int | None = None,
) -> JSONResponse:
    try:
        user = common.authentication.validate_token(token, configuration.gatway_url)
        receipts = [
            {
                k: (v if not isinstance(v, datetime) else v.isoformat())
                for k, v in receipt.model_dump().items()
            }
            for receipt in await db.queries.get_receipts(user.id, start, amount)
        ]
        logging.debug(f"Fetched receipts {str(receipts)} for used id {user.id}")

        return JSONResponse(content={"status": "success", "receipts": receipts})
    except common.authentication.UnauthenticatedError:
        return JSONResponse(status_code=401, content={"error": "Unauthenticated"})


@api.get("/receipt/{id}")
async def get_receipt(
    token: Annotated[str, Depends(common.authentication.oauth2_scheme)], id: int
) -> JSONResponse: ...


@api.post("/receipt")
async def create_receipt(
    token: Annotated[str, Depends(common.authentication.oauth2_scheme)],
    receiptData: Annotated[rf.ReceiptHeader, Depends(rf.ReceiptHeader)],
) -> JSONResponse:
    try:
        user = common.authentication.validate_token(token, configuration.gatway_url)

        if receiptData.name == "":
            raise Exception(f'Abbandoning creating receipt, name: "{receiptData.name}"')

        rightOfComplaintExpiration = None
        if receiptData.rightOfComplaintExpiration:
            rightOfComplaintExpiration = _parse_date(receiptData.rightOfComplaintExpiration)

        warrantyExpiration = None
        if receiptData.warrantyExpiration:
            warrantyExpiration = _parse_date(receiptData.warrantyExpiration)

        purchaseDate = None
        if receiptData.purchaseDate:
            purchaseDate = _parse_date(receiptData.purchaseDate)

        boughtAt = None
        if receiptData.boughtAt:
            boughtAt = receiptData.boughtAt

        receipt = Receipt(
            owner_id=user.id,
            name=receiptData.name,
            rightOfComplaintExpiration=rightOfComplaintExpiration,
            warrantyExpiration=warrantyExpiration,
            purchaseDate=purchaseDate,
            shop=boughtAt,
        )

        logging.info(f"Created receipt with info {str(dict(receipt))}")

        await db.queries.post_receipt(receipt)
        return JSONResponse(content={"success": True})

    except common.authentication.UnauthenticatedError:
        return JSONResponse(status_code=401, content={"error": "Unauthenticated"})
    except Exception as e:
        logging.error(f"Error creating receipt: {e}")
        return JSONResponse(status_code=400, content={"error": str(e)})
