import json
import logging

import configuration
import httpx
from fastapi import FastAPI, HTTPException, Request
from fastapi.responses import JSONResponse, Response

logging.info(f'Setting root path to "{configuration.root_path}"')
api = FastAPI(root_path=configuration.root_path, redirect_slashes=False)


async def forward_request(service_url: str, method: str, path: str, body=None, headers=None):
    async with httpx.AsyncClient() as client:
        url = f"{service_url}{path}"
        response = await client.request(method, url, content=body, headers=headers)
        return response


@api.api_route(
    "/{service}/{path:path}", methods=["GET", "POST", "PUT", "DELETE", "PATCH", "OPTIONS"]
)
async def gateway(service: str, path: str, request: Request):
    if service not in configuration.services:
        raise HTTPException(status_code=404, detail="Service not found")

    body = (
        (await request.body()).decode("utf-8")
        if request.method in ["POST", "PUT", "PATCH"]
        else None
    )

    logging.debug(f'Received request for service: "{service}", path: "{path}"')
    logging.debug(f'Request headers: "{request.headers}"')
    logging.debug(f'Request query parameters: "{request.query_params}"')
    logging.debug(f'Request body: "{body}"')

    service_url = configuration.services[service]
    headers = dict(request.headers)
    headers.pop("content-length", None)
    # headers.pop("accept", None)
    arguments = request.query_params

    logging.debug(
        f"Forwarding request to service: {service}, path: {path}, method: {request.method}, arguments: {arguments}, body: {body}, headers: {headers}"
    )

    response = await forward_request(
        "http://" + service_url,
        request.method,
        f"/{path}?{arguments}",
        body,
        headers,
    )
    try:
        content = response.json()
        return JSONResponse(status_code=response.status_code, content=content)
    except json.decoder.JSONDecodeError:
        return Response(
            status_code=response.status_code,
            content=response.content,
            headers=dict(response.headers),
        )
