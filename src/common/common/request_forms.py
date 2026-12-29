from fastapi import Header


class TokenHeader:
    def __init__(self, authorization: str = Header(alias="Authorization")):
        if not authorization.startswith("Bearer "):
            ...
        self.token = authorization[len("Bearer ") :]
