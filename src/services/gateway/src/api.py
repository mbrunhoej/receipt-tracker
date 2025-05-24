import configuration

from fastapi import FastAPI
from fastapi.responses import JSONResponse
from fastapi import HTTPException
import httpx
from requests import Request

api = FastAPI(root_path=configuration.root_path, redirect_slashes=False)


async def forward_request(
    service_url: str, method: str, path: str, body=None, headers=None
):
    async with httpx.AsyncClient() as client:
        url = f"{service_url}{path}"
        response = await client.request(method, url, json=body, headers=headers)
        return response


@api.api_route(
    "/{service}/{path:path}", methods=["GET", "POST", "PUT", "DELETE", "PATCH"]
)
async def gateway(service: str, path: str, request: Request):
    if service not in configuration.services:
        raise HTTPException(status_code=404, detail="Service not found")

    service_url = configuration.services[service]
    body = await request.json() if request.method in ["POST", "PUT", "PATCH"] else None
    headers = dict(request.headers)

    response = await forward_request(
        service_url, request.method, f"/{path}", body, headers
    )

    return JSONResponse(status_code=response.status_code, content=response.json())
