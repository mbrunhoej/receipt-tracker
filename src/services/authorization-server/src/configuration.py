import os

application_name = os.getenv("APPLICATION_NAME", "AuthorizationServer")
root_path = os.getenv("ROOT_PATH", "/")
version = os.getenv("VERSION", "0.0.0")
port = int(os.getenv("PORT", 8080))
cache_address = os.getenv("CACHE_ADDRESS")
cache_port = int(os.getenv("CACHE_PORT", 6379))

hashing_key = os.getenv("HASHING_KEY", None)
if hashing_key is None:
    raise ValueError("HASHING_KEY environment variable is not set.")
token_expire = int(os.getenv("TOKEN_EXPIRE", 3600))
