import io
from typing import cast

import minio
import urllib3

import configuration


def get_client() -> minio.Minio:
    client = minio.Minio(
        configuration.minio_address,
        access_key=configuration.minio_access_key,
        secret_key=configuration.minio_secret_key,
        secure=configuration.minio_secure,
    )
    return client


def upload_file(id: str, file: bytes, file_length: int) -> None:
    client = get_client()
    bucket_name = configuration.minio_bucket_name
    object_name = id
    file_stream = io.BytesIO(file)
    client.put_object(bucket_name, object_name, file_stream, file_length)


def download_file(id: str) -> bytes:
    client = get_client()
    bucket_name = configuration.minio_bucket_name
    object_name = id

    response = cast(
        urllib3.response.HTTPResponse, client.get_object(bucket_name, object_name)
    )
    file_data = response.read()
    response.close()
    return file_data


def delete_file(id: str) -> None:
    client = get_client()
    bucket_name = configuration.minio_bucket_name
    object_name = id
    client.remove_object(bucket_name, object_name)
