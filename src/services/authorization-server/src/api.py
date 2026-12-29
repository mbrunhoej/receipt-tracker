import logging
from typing import Annotated

import bcrypt
import configuration
import requests
from fastapi import Depends, FastAPI
from fastapi.middleware.cors import CORSMiddleware
from fastapi.responses import JSONResponse
from fastapi.security import OAuth2PasswordRequestForm
from jose import JWTError, jwt

import common

logging.info(f'Setting root path to "{configuration.root_path}"')
api = FastAPI(root_path=configuration.root_path, redirect_slashes=False)

origins = ["https://receipt-tracker.lan", "http://localhost:8003"]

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
        f"{configuration.gateway_url}/user-manager/user/{username}",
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
    cache.set(token, "id", data.get("id"), expire=configuration.token_expire)
    logging.info(f"Token {token} stored in cache for user {user}.")
    return token


@api.post("/token")
async def post_login(data: Annotated[OAuth2PasswordRequestForm, Depends()]) -> JSONResponse:
    logging.debug(f"Authentication user {data.username}")
    try:
        return JSONResponse(
            {
                "access_token": await authenticate_user(data.username, data.password),
                "token_type": "bearer",
            }
        )
    except Exception as e:
        logging.error(f"Authentication failed for user {data.username}: {e}")
        return JSONResponse({"status": "error", "message": str(e)}, status_code=401)


@api.options("/token")
async def preflight_token() -> JSONResponse:
    return JSONResponse(status_code=204)


@api.post("/introspect")
async def introspect_token(
    token: Annotated[str, Depends(common.authentication.oauth2_scheme)],
) -> JSONResponse:
    try:
        logging.debug(f"Introspecting token: {token}")
        cache = common.cache.Cache(configuration.cache_address, port=configuration.cache_port)
        cache.connect()
        user_id = cache.get(token, "id")

        logging.debug(f"Token ID from cache: {user_id}")

        if not id:
            logging.info(f"Token {data.token} not found in cache.")
            return JSONResponse(
                status_code=401, content={"active": False, "message": "Token not found."}
            )

    except Exception as e:
        logging.error(f"Cache error during introspection: {e}")
        return JSONResponse(status_code=500, content={"message": "Cache error.", "error": str(e)})

    try:
        jwt.decode(token, configuration.hashing_key, algorithms=["HS256"])
        logging.debug(f"Token {token} is valid for id {user_id}.")
        return JSONResponse(status_code=200, content={"active": True, "id": user_id})
    except JWTError as e:
        logging.error(f"Token introspection failed: {e}")
        return JSONResponse(status_code=401, content={"active": False, "message": str(e)})
