import os

application_name = os.getenv("APPLICATION_NAME", "UserManager")
root_path = os.getenv("ROOT_PATH", "/api/user-manager")
version = os.getenv("VERSION", "0.0.0")
port = int(os.getenv("PORT", 8004))
database_name = os.getenv("DATABASE_NAME", "user_manager")
database_address = os.getenv("DATABASE_ADDRESS", "host.docker.internal")
database_port = int(os.getenv("DATABASE_PORT", 5432))
database_username = os.getenv("DATABASE_USERNAME", "postgres")
database_password = os.getenv("DATABASE_PASSWORD", "postgres")
cache_address = os.getenv("CACHE_ADDRESS")
gateway_url = os.getenv("GATEWAY_URL", "http://host.docker.internal:8000")
