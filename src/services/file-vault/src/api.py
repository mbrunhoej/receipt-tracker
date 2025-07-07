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
from sqlalchemy import delete, select
import requests
from fastapi.responses import JSONResponse
from fastapi.middleware.cors import CORSMiddleware
import json

def serialize_dict(rows:  File) -> list[dict]:
    logging.debug(f"Serializing item {rows}.")
    serialized = [
        {
            k: v.isoformat() if isinstance(v, datetime) else v
            for k, v in dict(row).items()
        }
        for row in rows
    ]
    logging.debug(f"Serialized dict: {serialized}")
    return serialized


logging.info(f"Setting root path to {configuration.root_path}")
api = FastAPI(root_path=configuration.root_path, redirect_slashes=False)

origins = [
    "https://receipt-tracker.lan",
]

logging.info(f"Adding CORS middleware with origins: {origins}")

api.add_middleware(
    CORSMiddleware,
    allow_origins=origins,  # Or ["*"] for all
    allow_credentials=True,
    allow_methods=["*"],  # e.g. ["GET", "POST"]
    allow_headers=["*"],  # e.g. ["Content-Type", "Authorization"]
)


@api.get("/")
async def root() -> JSONResponse:
    return JSONResponse(
        {
            "version": configuration.version,
            "root_path": configuration.root_path,
            "file_count": int(await db.queries.get_file_count()),
        }
    )

@api.get("/file")
async def get_file(id: int) -> StreamingResponse:
    file = await db.queries.get_file(id)
    logging.info(f"Downloading file with UUID: {file.uuid} and name: {file.name}")
    file_object = object_storage.download_file(file.uuid)
    return StreamingResponse(
        io.BytesIO(file_object),
        media_type="application/octet-stream",
        headers={"Content-Disposition": f"attachment; filename={file.name}"},
    )


@api.get("/file/data")
async def get_file_data(id: int) -> JSONResponse:
    try:
        data = await db.queries.get_file(id)
    except ValueError as e:
        logging.error(f"Error retrieving file data: {e}")
        return JSONResponse(
            status_code=404,
            content={"result": "error", "message": str(e)},
        )
    logging.info(f"Retrieved file data for ID {id}")
    logging.debug(f"Retrieved file data: {data}")
    return JSONResponse(data.model_dump_json(indent=2))


@api.get("/files/data/all")
async def get_file_list_all() -> JSONResponse:
    try:
        data = await db.queries.get_files()
    except ValueError as e:
        logging.error(f"Error retrieving file data: {e}")
        return JSONResponse(
            status_code=404,
            content={"result": "error", "message": str(e)},
        )
    logging.info(f"Retrieved file data for ID {id}")
    logging.debug(f"Retrieved file data: {data}")
    return JSONResponse([d.model_dump_json(indent=2) for d in data])


@api.post("/file")
async def post_file(
    name: str,
    file_obj: Annotated[bytes, fastapi.File()],
    owner_id: int,
) -> JSONResponse:
    uuid = id.generate_uuid()
    size = len(file_obj)
    logging.info(f"Uploading file: {uuid}")
    object_storage.upload_file(uuid, file_obj, size)

    file = File(
        size=size,
        uuid=uuid,
        owner_id=owner_id,
        name=name,
        type=mimetypes.guess_type(name)[0] or "application/octet-stream",
    )

    async with get_session() as session:
        session.add(file)
        await session.commit()
    return JSONResponse(status_code=200, content={"result": "success", "id": file.id})


@api.delete("/file")
async def delete_file(id: int) -> JSONResponse:
    try:
        file = await db.queries.get_file(id)
        object_storage.delete_file(file.uuid)
    except Exception as e:
        logging.error(f"Error deleting file: {e}")
        return JSONResponse({"result": "error", "message": str(e)})
    engine = db.queries.get_engine()
    async with engine.begin() as conn:
        await conn.execute(delete(File).where(File.id == id))
    return JSONResponse(
        status_code=200,
        content={"result": "success", "message": "File deleted successfully"},
    )
