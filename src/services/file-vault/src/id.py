import uuid


def generate_uuid() -> str:
    return str(uuid.uuid4())


def is_uuid(id: str) -> bool:
    try:
        uuid_obj = uuid.UUID(id, version=4)
    except ValueError:
        return False
    return str(uuid_obj) == id
