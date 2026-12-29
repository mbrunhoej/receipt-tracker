from datetime import datetime, timezone
from typing import Optional

from sqlmodel import Field, SQLModel


class File(SQLModel, table=True):
    __tablename__ = "files"
    id: Optional[int] = Field(default=None, primary_key=True)
    owner_id: int = Field(index=True)
    name: str = Field()
    size: int = Field()
    uuid: str = Field(index=True, unique=True)
    type: str = Field()
    created_at: Optional[datetime] = Field(default_factory=lambda: datetime.now(timezone.utc))
