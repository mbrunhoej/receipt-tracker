import logging
from dataclasses import dataclass

import requests
from fastapi.security import OAuth2PasswordBearer

_gateway_url = "http://localhost:8001"
oauth2_scheme = OAuth2PasswordBearer(tokenUrl=f"{_gateway_url}/token")


@dataclass
class User:
    id: int


class UnauthenticatedError(Exception):
    pass


def validate_token(token: str, gateway_url: str) -> User:
    logging.debug(f"Validating token: {token}")
    logging.debug(
        f" Sending introspection request to {gateway_url}/authorization-server/introspect"
    )

    response = requests.post(
        f"{gateway_url}/authorization-server/introspect",
        headers={
            "accept": "application/json",
            "Content-Type": "application/x-www-form-urlencoded",
            "Authorization": f"Bearer {token}",
        },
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

    logging.debug(f"Token for user {token_data.get('user', 'unknown')} is valid")
    logging.debug(f"Token data: {token_data}")

    if token_data.get("active") != True:
        logging.info(f"Token for user {token_data.get('user', 'unknown')} is not active")
        raise UnauthenticatedError

    return User(token_data.get("id"))
