import logging
from datetime import datetime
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


@api.get("/")
async def root() -> JSONResponse:
    return JSONResponse(
        content={
            "version": configuration.version,
            "root_path": configuration.root_path,
        }
    )


@api.post("/receipt")
async def create_receipt(
    tokenData: Annotated[rf.TokenHeader, Depends(rf.TokenHeader)],
    receiptData: Annotated[rf.ReceiptHeader, Depends(rf.ReceiptHeader)],
) -> JSONResponse:
    try:
        user = common.authentication.validate_token(tokenData.token, configuration.gatway_url)
        logging.debug(f"User {user.id} authenticated with token {tokenData.token}")

        if receiptData.name == "":
            raise Exception(f'Abbandoning creating receipt, name: "{receiptData.name}"')

        rightOfComplaintExpiration = None
        if receiptData.rightOfComplaintExpiration:
            rightOfComplaintExpiration = datetime.fromisoformat(
                receiptData.rightOfComplaintExpiration
            )

        warrantyExpiration = None
        if receiptData.warrantyExpiration:
            warrantyExpiration = datetime.fromisoformat(receiptData.warrantyExpiration)

        purchaseDate = None
        if receiptData.purchaseDate:
            purchaseDate = datetime.fromisoformat(receiptData.purchaseDate)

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
