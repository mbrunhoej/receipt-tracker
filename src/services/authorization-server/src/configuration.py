import os

application_name = os.getenv("APPLICATION_NAME", "AuthorizationServer")
root_path = os.getenv("ROOT_PATH", "/api/authorization-server")
version = os.getenv("VERSION", "0.0.0")
port = int(os.getenv("PORT", 8001))
cache_address = os.getenv("CACHE_ADDRESS", "host.docker.internal")
cache_port = int(os.getenv("CACHE_PORT", 6379))
hashing_key = os.getenv("HASHING_KEY", "unset")
token_expire = int(os.getenv("TOKEN_EXPIRE", 3600))
gateway_url = os.getenv("GATEWAY_URL", "http://host.docker.internal:8000")
