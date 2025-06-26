import logging

import configuration
from fastapi import FastAPI
import requests
from db.tables.receipts import Receipt
import db
import db.queries
from fastapi.middleware.cors import CORSMiddleware
from fastapi.responses import JSONResponse
from sqlalchemy import delete, select, text

def validate_token(token: str) -> dict:
    logging.debug(f"Validating token: {token}")
    logging.debug(f" Sending introspection request to http://{configuration.gatway_url}/authorization-server/introspect")
    response = requests.post(
        f"http://{configuration.gatway_url}/authorization-server/introspect",
        data=f"token={token}",
    )
    token_data = response.json()
    if response.status_code != 200:
        logging.debug(
            f"Failed to introspect token for user {token_data.get('user', 'unknown')}: {response.status_code} - {response.text}"
        )
        raise Exception(f"Invalid token for user: {token_data.get('user', 'unknown')}")
    if not token_data.get("active"):
        logging.error(f"Token for user {token_data.get('user', 'unknown')} is not active")
        raise Exception("Token is not active")
    return token_data

logging.info(f"Setting root path to {configuration.root_path}")
api = FastAPI(root_path=configuration.root_path, redirect_slashes=False)

origins = [
    "https://receipt-tracker.lan",
]

logging.info(f"Adding CORS middleware with origins: {origins}")

api.add_middleware(
    CORSMiddleware,
    allow_origins=origins,          # Or ["*"] for all
    allow_credentials=True,
    allow_methods=["*"],            # e.g. ["GET", "POST"]
    allow_headers=["*"],            # e.g. ["Content-Type", "Authorization"]
)


@api.get("/")
async def root() -> dict[str, str | int]:
    return {
        "version": configuration.version,
        "root_path": configuration.root_path,
    }

@api.get("/receipts")
async def get_receipts(token: str) -> JSONResponse:
    try:
        user_data = validate_token(token)
    except Exception as e:
        logging.error(f"Token validation failed: {e}")
        return JSONResponse(status_code=401, content={"error": str(e)})

    engine = db.queries.get_engine()
    async with engine.begin() as conn:
        result = await conn.execute(select(Receipt).where(Receipt.owner_id == id))
        return result.mappings().all()