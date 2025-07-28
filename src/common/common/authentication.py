import logging
from dataclasses import dataclass

import requests


@dataclass
class Token:
    active: bool
    user: str


def validate_token(token: str, gateway_url: str) -> Token:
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
    return Token(active=token_data.get("active", False), user=token_data.get("user"))
