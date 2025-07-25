import os

application_name = os.getenv("APPLICATION_NAME", "FileVault")
root_path = os.getenv("ROOT_PATH", "/api/file-vault")
version = os.getenv("VERSION", "0.0.0")
port = int(os.getenv("PORT", 8002))
database_name = os.getenv("DATABASE_NAME", "file_vault")
database_address = os.getenv("DATABASE_ADDRESS", "host.docker.internal")
database_port = int(os.getenv("DATABASE_PORT", 5432))
database_username = os.getenv("DATABASE_USERNAME", "postgres")
database_password = os.getenv("DATABASE_PASSWORD", "postgres")
minio_access_key = os.getenv("MINIO_ACCESS_KEY", "minioadmin")
minio_secret_key = os.getenv("MINIO_SECRET_KEY", "minioadmin")
minio_bucket_name = os.getenv("MINIO_BUCKET_NAME", "receipt-tracker")
minio_address = os.getenv("MINIO_ADDRESS", "host.docker.internal:9000")
minio_secure = os.getenv("MINIO_SECURE", "false").lower() == "true"
cache_address = os.getenv("CACHE_ADDRESS")
gateway_url = os.getenv("GATEWAY_URL", "http://host.docker.internal:8000")
