import os

application_name = os.getenv("APPLICATION_NAME", "AuthorizationServer")
root_path = os.getenv("ROOT_PATH", "/")

with open("/VERSION", "r") as file:
    version = file.read().strip()
version = os.getenv("VERSION", version)
port = int(os.getenv("PORT", 8080))
cache_address = os.getenv("CACHE_ADDRESS", "cache.local")
cache_port = int(os.getenv("CACHE_PORT", 6379))

hashing_key = os.getenv("HASHING_KEY", "unset")
if hashing_key == "unset":
    raise ValueError("HASHING_KEY environment variable is not set.")
token_expire = int(os.getenv("TOKEN_EXPIRE", 3600))

gatway_url = os.getenv("GATEWAY_URL", "http://gateway:8080")
