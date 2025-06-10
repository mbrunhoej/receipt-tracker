import io
import json
import logging
import mimetypes
from datetime import datetime
from typing import Annotated

import configuration
import db
import db.queries
import fastapi
import id
import object_storage
from db.queries import get_session
from db.tables.files import File
from fastapi import FastAPI
from fastapi.responses import StreamingResponse
from sqlalchemy import delete, select, text
import requests
from fastapi.responses import JSONResponse
from fastapi.middleware.cors import CORSMiddleware


def validate_token(token: str) -> dict:
    logging.debug(f"Validating token: {token}")
    logging.debug(f" Sending introspection request to http://{configuration.gatway_url}/authorization-server/introspect")
    response = requests.post(
        f"http://{configuration.gatway_url}/authorization-server/introspect",
        data=f"token={token}",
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
    return token_data


api = FastAPI(root_path=configuration.root_path, redirect_slashes=False)

origins = [
    #"http://localhost:8080",
    #"http://127.0.0.1:8080",
    #"http://api.receipt-tracker.lan",
    #"http://file-vault",
    "*"
]

logging.info(f"Adding CORS middleware with origins: {origins}")

api.add_middleware(
    CORSMiddleware,
    allow_origins=origins,          # Or ["*"] for all
    allow_credentials=True,
    allow_methods=["*"],            # e.g. ["GET", "POST"]
    allow_headers=["*"],            # e.g. ["Content-Type", "Authorization"]
)


@api.get("/")
async def root() -> dict[str, str | int]:
    return {
        "version": configuration.version,
        "root_path": configuration.root_path,
        "file_count": int(await db.queries.get_file_count()),
    }


@api.get("/files/all")
async def get_file_list_all() -> list[dict[str, str | int | datetime]]:
    engine = db.queries.get_engine()
    async with engine.begin() as conn:
        result = await conn.execute(select(File))
        files = result.mappings().all()
        return files


@api.get("/files")
async def get_file_list(token: str, product_id: str) -> JSONResponse:
    try:
        validate_token(token)
    except Exception as e:
        logging.error(f"Token validation failed: {e}")
        return JSONResponse(status_code=401, content={"error": str(e)})

    engine = db.queries.get_engine()
    async with engine.begin() as conn:
        result = await conn.execute(select(File).where(File.product_id == product_id))
        return result.mappings().all()


@api.get("/file")
async def get_file(token: str, id: int) -> StreamingResponse:
    try:
        validate_token(token)
    except Exception as e:
        logging.error(f"Token validation failed: {e}")
        return StreamingResponse(status_code=401, content={"error": str(e)})

    file = await db.queries.get_file(id)
    file_object = object_storage.download_file(file.uuid)
    return StreamingResponse(
        io.BytesIO(file_object),
        media_type="application/octet-stream",
        headers={"Content-Disposition": f"attachment; filename={file.file_name}"},
    )


@api.get("/file/count")
async def get_file_count(product_id: str) -> dict[str, str | int]:
    return {
        "result": "success",
        "count": await db.queries.get_file_count_by_product(product_id),
    }


@api.get("/file/data")
async def get_file_data(uuid: str):
    if not id.is_uuid(uuid):
        return json.dumps({"error": "Invalid UUID"})
    return await db.queries.get_file(uuid)


@api.post("/file")
async def post_file(
    token: str,
    product_id: str,
    name: str,
    alias: str,
    file_obj: Annotated[bytes, fastapi.File()],
) -> JSONResponse:
    try:
        token_data = validate_token(token)
    except Exception as e:
        logging.error(f"Token validation failed: {e}")
        return JSONResponse(status_code=401, content={"error": str(e)})

    if not id.is_uuid(product_id):
        return JSONResponse(status_code=400, content={"error": "Invalid product ID"})

    if (
        await db.queries.get_file_count_by_product(product_id)
        >= configuration.max_files_per_product
    ):
        return JSONResponse(
            status_code=400,
            content={
                "error": "Maximum number of files reached for this product",
                "max_files": configuration.max_files_per_product,
            },
        )

    uuid = id.generate_uuid()
    size = len(file_obj)
    logging.info(f"Uploading file: {uuid}")
    object_storage.upload_file(uuid, file_obj, size)

    file = File(
        size=size,
        uuid=uuid,
        owner_id=token_data.get("id"),
        product_id=product_id,
        name=name,
        alias=alias,
        type=mimetypes.guess_type(name)[0] or "application/octet-stream",
    )

    async with get_session() as session:
        session.add(file)
        await session.commit()
    return JSONResponse(
        status_code=200, content={"result": "success", "file_id": file.id}
    )


@api.delete("/file")
async def delete_file(token: str, id: int) -> JSONResponse:
    validate_token(token)

    try:
        file = await db.queries.get_file(id)
        object_storage.delete_file(file.uuid)
    except Exception as e:
        logging.error(f"Error deleting file: {e}")
        return {"result": "error", "message": str(e)}
    engine = db.queries.get_engine()
    async with engine.begin() as conn:
        await conn.execute(delete(File).where(File.id == id))
    return JSONResponse(
        status_code=200,
        content={"result": "success", "message": "File deleted successfully"},
    )
