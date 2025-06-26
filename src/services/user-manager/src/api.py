import json
import logging

import configuration
import db
import db.queries

import fastapi
from db.queries import get_session, insert_user
from fastapi import FastAPI
from fastapi.responses import StreamingResponse
import request_forms as rf
from typing import Annotated
from fastapi import Depends, HTTPException, status
import bcrypt
from fastapi.middleware.cors import CORSMiddleware
import fastapi.responses
from fastapi.responses import JSONResponse

logging.info(f"Setting root path to {configuration.root_path}")
api = FastAPI(root_path=configuration.root_path, redirect_slashes=False)

origins = [
    "http://api.receipt-tracker.lan",
]

logging.info(f"Adding CORS middleware with origins: {origins}")

api.add_middleware(
    CORSMiddleware,
    allow_origins=origins,          # Or ["*"] for all
    allow_credentials=True,
    allow_methods=["*"],            # e.g. ["GET", "POST"]
    allow_headers=["*"],            # e.g. ["Content-Type", "Authorization"]
)

def hash_password(password: str) -> str:
    return bcrypt.hashpw(password.encode(), bcrypt.gensalt()).decode("utf-8")


def validate_username(username: str) -> None:
    if not username.isalnum():
        raise HTTPException(
            status_code=status.HTTP_400_BAD_REQUEST,
            detail="Username must be alpha numeric.",
        )
    if username[0].isdigit():
        raise HTTPException(
            status_code=status.HTTP_400_BAD_REQUEST,
            detail="Username must start with a letter.",
        )
    if len(username) < 2:
        raise HTTPException(
            status_code=status.HTTP_400_BAD_REQUEST,
            detail="Username must have a lenght of at least 2 digits.",
        )
    if len(username) > 14:
        raise HTTPException(
            status_code=status.HTTP_400_BAD_REQUEST,
            detail="Username must have a lenght of maximum 14 digits.",
        )


def validate_password(password: str) -> None:
    if len(password) < 6:
        raise HTTPException(
            status_code=status.HTTP_400_BAD_REQUEST,
            detail="Password must have a lenght of at least 6 digits.",
        )
    if len(password) > 63:
        raise HTTPException(
            status_code=status.HTTP_400_BAD_REQUEST,
            detail="Password must have a lenght of maximum 63 digits.",
        )
    if " " in password:
        raise HTTPException(
            status_code=status.HTTP_400_BAD_REQUEST,
            detail="Password must not contain empty space.",
        )


@api.get("/")
async def root() -> dict[str, str | int]:
    return {
        "version": configuration.version,
        "root_path": configuration.root_path,
        "user_count": int(await db.queries.get_user_count()),
    }


async def _create_user(username: str, password: str) -> None:
    validate_username(username)
    validate_password(password)
    hashed_password = hash_password(password)
    await db.queries.insert_user(username, hashed_password)


@api.post("/user")
async def create_user(data: Annotated[rf.NewUser, Depends()]) -> dict[str, str]:
    try:
        await _create_user(data.username, data.password)
        return {
            "result": "success",
        }
    except Exception as e:
        return {
            "error": str(e),
        }


@api.get("/user/data")
async def get_data(user: str) -> JSONResponse:
    try:
        logging.debug(f"Fetching hashed password for user: {user}")
        data = await db.queries.get_user_from_database(user)
        return JSONResponse(data)
    except Exception as e:
        return JSONResponse(
            status_code=404,
            content={"error": str(e)},
        )
