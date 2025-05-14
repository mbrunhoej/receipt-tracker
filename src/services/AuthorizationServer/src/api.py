import io
import json
import logging
import mimetypes
from datetime import datetime
from fastapi import Depends
from typing import Annotated

import configuration
import requests
from fastapi import FastAPI
from fastapi.responses import StreamingResponse
from sqlalchemy import delete, select, text
from datetime import timedelta, timezone
from jwt import jwt
import bcrypt
import cache as cache
import request_forms as rf


api = FastAPI(root_path=configuration.root_path, redirect_slashes=False)


@api.get("")
async def root() -> dict[str, str | int]:
    return {
        "version": configuration.version,
        "root_path": configuration.root_path,
        # "token_count": int(await db.queries.get_active_token_count()),
    }

def _verify_password(password: str, hashed_password: str) -> bool:
    return bcrypt.checkpw(password.encode(), hashed_password.encode())

#TODO make async
def _query_hashed_password(username: str) -> str:
    response = requests.get("http://user-manager/user/hashed_password", params={"username": username})
    if response.status_code != 200:
        raise Exception(f"User {username} not found.")
    return response.json()["hashed_password"]

def create_token(username: str) -> str:
    _data = {"sub": username}
    return jwt.encode(
        _data,
        configuration.hashing_key,
        algorithm="HS256",
    )

async def authenticate_user(user: str, password: str) -> str:
    hashed_password = _query_hashed_password(user)
    if not _verify_password(password, hashed_password):
        raise Exception("Invalid credentials.")
    token = create_token(user)
    cache.Cache(configuration.cache_address, configuration.cache_port).set(
        token, 
        "user", 
        user, 
        expire=configuration.token_expire
    )
    return token

@api.post("/token")
async def post_login(
    data: Annotated[rf.Login, Depends()],
) -> dict[str, str]:
    return {
            "status": "success",
            "token": await authenticate_user(data.username, data.password)
        }