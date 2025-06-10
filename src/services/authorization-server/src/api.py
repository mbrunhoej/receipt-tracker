from fastapi import Depends
from typing import Annotated

import configuration
import requests
from fastapi import FastAPI
from jose import jwt, JWTError
import bcrypt
from cache import Cache
import request_forms as rf
import logging
from fastapi.responses import JSONResponse
from fastapi.middleware.cors import CORSMiddleware


api = FastAPI(root_path=configuration.root_path, redirect_slashes=False)

origins = [
    #"http://localhost:8080",
    #"http://127.0.0.1:8080",
    #"http://api.receipt-tracker.lan",
    #"http://authorization-server",
    "*"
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
        # "token_count": int(await db.queries.get_active_token_count()),
    }


def _verify_password(password: str, hashed_password: str) -> bool:
    return bcrypt.checkpw(password.encode(), hashed_password.encode())


# TODO make async
def _query_hashed_password(username: str) -> str:
    response = requests.get(
        f"http://{configuration.gatway_url}/user-manager/user/hashed_password",
        params={"user": username},
    )
    if response.status_code != 200:
        logging.error(
            f"Failed to fetch hashed password for user {username}: {response.status_code} - {response.text}"
        )
        raise Exception(response.text)
    hashed_password = response.json().get("hashed_password")
    logging.debug(f"Fetched hashed password for user {username}: {hashed_password}")
    return hashed_password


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
    cache = Cache(configuration.cache_address, port=configuration.cache_port)
    cache.connect()
    cache.set(token, "user", user, expire=configuration.token_expire)
    return token


@api.post("/token")
async def post_login(
    data: Annotated[rf.Login, Depends()],
) -> dict[str, str]:
    try:
        return {
            "status": "success",
            "token": await authenticate_user(data.username, data.password),
        }
    except Exception as e:
        logging.error(f"Authentication failed for user {data.username}: {e}")
        return {"status": "error", "message": str(e)}


@api.post("/introspect")
async def introspect_token(
    data: Annotated[rf.TokenHeader, Depends(rf.TokenHeader)],
) -> JSONResponse:
    try:
        logging.debug(f"Introspecting token: {data.token}")
        cache = Cache(configuration.cache_address, port=configuration.cache_port)
        cache.connect()
        user = cache.get(data.token, "user")
        active = cache.get(data.token, "active")
        logging.debug(f"Introspecting token: {data.token}, user: {user}, active: {active}")
        if not user:
            logging.warning(f"Token {data.token} not found in cache.")
            return JSONResponse(
                status_code=401, content={"active": False, "message": "Token not found."}
            )
    except Exception as e:
        logging.error(f"Cache error during introspection: {e}")
        return JSONResponse(
            status_code=500, content={"active": False, "message": "Cache error."}
        )

    try:
        jwt.decode(data.token, configuration.hashing_key, algorithms=["HS256"])
        logging.debug(f"Token {data.token} is valid for user {user}.")
        return JSONResponse(
            status_code=200, content={"active": True, "user": user}
        )
    except JWTError as e:
        logging.error(f"Token introspection failed: {e}")
        return JSONResponse(
            status_code=401, content={"active": False, "message": str(e)}
        )
