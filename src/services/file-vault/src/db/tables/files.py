from sqlmodel import SQLModel, Field
from sqlalchemy.orm import declarative_base
from datetime import datetime, timezone
from db.engine import get_engine
from sqlalchemy import Column, event
import logging
from typing import Optional


class File(SQLModel, table=True):
    __tablename__ = "files"
    id: Optional[int] = Field(default=None, primary_key=True)
    owner_id: int = Field(index=True)
    name: str = Field()
    size: int = Field()
    uuid: str = Field(index=True, unique=True)
    type: str = Field()
    created_at: Optional[datetime] = Field(default_factory=lambda: datetime.now())
