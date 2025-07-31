import logging
from dataclasses import dataclass

import requests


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
        data={"token": token},
        headers={
            "accept": "application/json",
            "Content-Type": "application/x-www-form-urlencoded",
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
