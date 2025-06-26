import os

application_name = os.getenv("APPLICATION_NAME", "ReceiptManager")
root_path = os.getenv("ROOT_PATH", "/")

with open("/VERSION", "r") as file:
    version = file.read().strip()
version = os.getenv("VERSION", version)
port = int(os.getenv("PORT", 8080))
database_name = os.getenv("DATABASE_NAME", "receipt_manager")
database_address = os.getenv("DATABASE_ADDRESS", "localhost")
database_port = int(os.getenv("DATABASE_PORT", 5432))
database_username = os.getenv("DATABASE_USERNAME", "receipt_manager")
database_password = os.getenv("DATABASE_PASSWORD", "")
cache_address = os.getenv("CACHE_ADDRESS")
gatway_url = os.getenv("GATEWAY_URL", "http://gateway:8080")
