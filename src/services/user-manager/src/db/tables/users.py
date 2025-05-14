from sqlmodel import SQLModel, Field
from sqlalchemy.orm import declarative_base
from datetime import datetime, timezone
from db.engine import get_engine
from sqlalchemy import Column, event
import logging
from typing import Optional


class User(SQLModel, table=True):
    __tablename__ = "users"
    id: Optional[int] = Field(default=None, primary_key=True)
    username: str = Field(index=True, unique=True)
    password_hash: str = Field()
    created_at: Optional[datetime] = Field(
        default_factory=lambda: datetime.now()
    )
    updated_at: Optional[datetime] = Field(
        default_factory=lambda: datetime.now()
    )


@event.listens_for(User, "before_update")
def receive_before_update(mapper, connection, target):
    target.updated_at = datetime.now()
    logging.debug(f"Updated timestamp for {User.username} set to {target.updated_at}")
