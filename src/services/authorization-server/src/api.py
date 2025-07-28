import logging
from typing import Annotated

import bcrypt
import configuration
import request_forms as rf
import requests
from fastapi import Depends, FastAPI
from fastapi.middleware.cors import CORSMiddleware
from fastapi.responses import JSONResponse
from jose import JWTError, jwt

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
async def root() -> dict[str, str | int]:
    return {
        "version": configuration.version,
        "root_path": configuration.root_path,
        # "token_count": int(await db.queries.get_active_token_count()),
    }


def _verify_password(password: str, hashed_password: str) -> bool:
    try:
        return bcrypt.checkpw(password.encode(), hashed_password.encode())
    except Exception as e:
        logging.error(f"Password verification failed: {e}")
        return False


def _query_user_data(username: str) -> dict:
    response = requests.get(
        f"{configuration.gateway_url}/user-manager/user/data",
        params={"user": username},
    )
    if response.status_code != 200:
        logging.error(
            f"Failed to fetch hashed password for user {username}: {response.status_code} - {response.text}"
        )
        raise Exception(response.text)
    return response.json()


def create_token(user_data: dict) -> str:
    return jwt.encode(
        user_data,
        configuration.hashing_key,
        algorithm="HS256",
    )


async def authenticate_user(user: str, password: str) -> str:
    data = _query_user_data(user)
    logging.info(f"Fetched user data: {data}")
    if not _verify_password(password, data["password_hash"]):
        logging.debug(f"Password verification failed for user {user}.")
        raise Exception("Invalid credentials.")
    logging.info(f"Password for user {user} verified successfully.")
    token = create_token(data)
    logging.info(f"Token created for user {user}: {token}")
    cache = common.cache.Cache(configuration.cache_address, port=configuration.cache_port)
    cache.connect()
    cache.set(token, "user", user, expire=configuration.token_expire)
    logging.info(f"Token {token} stored in cache for user {user}.")
    return token


@api.post("/token")
async def post_login(
    data: Annotated[rf.Login, Depends()],
) -> JSONResponse:
    logging.debug(f"Authentication user {data.username}")
    try:
        return JSONResponse(
            {
                "status": "success",
                "token": await authenticate_user(data.username, data.password),
                "expires_in": configuration.token_expire,
            }
        )
    except Exception as e:
        logging.error(f"Authentication failed for user {data.username}: {e}")
        return JSONResponse({"status": "error", "message": str(e)}, status_code=401)


@api.post("/introspect")
async def introspect_token(
    data: Annotated[rf.TokenHeader, Depends(rf.TokenHeader)],
) -> JSONResponse:
    try:
        logging.debug(f"Introspecting token: {data.token}")
        cache = common.cache.Cache(configuration.cache_address, port=configuration.cache_port)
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
        return JSONResponse(status_code=500, content={"active": False, "message": "Cache error."})

    try:
        jwt.decode(data.token, configuration.hashing_key, algorithms=["HS256"])
        logging.debug(f"Token {data.token} is valid for user {user}.")
        return JSONResponse(status_code=200, content={"active": True, "user": user})
    except JWTError as e:
        logging.error(f"Token introspection failed: {e}")
        return JSONResponse(status_code=401, content={"active": False, "message": str(e)})
