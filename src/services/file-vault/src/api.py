import io
import json
import logging
import mimetypes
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
from fastapi.responses import JSONResponse
from fastapi.middleware.cors import CORSMiddleware
import json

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
        }
    )

@api.get("/file", response_model=None)
async def get_file(id: int) -> StreamingResponse | JSONResponse:
    try:
        data = await db.queries.get_file(id)
    except ValueError as e:
        logging.error(f"Error retrieving file data: {e}")
        return JSONResponse(
            status_code=404,
            content={"result": "error", "message": str(e)},
        )
    logging.info(f"Downloading file with UUID: {data.uuid} and name: {data.name}")
    file_object = object_storage.download_file(data.uuid)
    return StreamingResponse(
        io.BytesIO(file_object),
        media_type="application/octet-stream",
        headers={"Content-Disposition": f"attachment; filename={data.name}"},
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
    return JSONResponse(json.loads(data.model_dump_json(indent=2)))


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
    return JSONResponse([json.loads(d.model_dump_json()) for d in data])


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
    await db.queries.delete_file(id)
    return JSONResponse(
        status_code=200,
        content={"result": "success", "message": "File deleted successfully"},
    )
