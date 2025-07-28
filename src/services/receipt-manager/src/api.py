import logging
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
async def create_receipt(data: Annotated[rf.TokenHeader, Depends(rf.TokenHeader)]) -> JSONResponse:
    try:
        common.authentication.validate_token(data.token, configuration.gatway_url)
        receipt = Receipt()
        db.queries.post_receipt(receipt)
        return JSONResponse(content={"success": True})

    except Exception as e:
        logging.error(f"Error creating receipt: {e}")
        return JSONResponse(status_code=401, content={"error": str(e)})
