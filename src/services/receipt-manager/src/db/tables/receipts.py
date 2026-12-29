import logging
from datetime import datetime, timezone
from typing import Optional

from sqlalchemy import Column, String, event
from sqlmodel import Field, SQLModel


class Receipt(SQLModel, table=True):
    __tablename__ = "receipts"
    id: Optional[int] = Field(default=None, primary_key=True)
    owner_id: str = Field(index=True)
    name: str = Field(sa_column=Column(String(60), nullable=False))
    rightOfComplaintExpiration: Optional[datetime] = Field(default=None)
    warrantyExpiration: Optional[datetime] = Field(default=None)
    purchaseDate: Optional[datetime] = Field(default=None)
    identifier: Optional[str] = Field(default=None)
    shop: Optional[str] = Field(default=None, sa_column=Column(String(100)))
    created_at: Optional[datetime] = Field(default_factory=lambda: datetime.now(timezone.utc))
    updated_at: Optional[datetime] = Field(default_factory=lambda: datetime.now(timezone.utc))


@event.listens_for(Receipt, "before_insert")
def receive_before_insert(mapper, connection, target):
    target.created_at = datetime.now(timezone.utc)
    target.updated_at = datetime.now(timezone.utc)
    logging.debug(f"Set created_at and updated_at for new Receipt with name: {str(target.name)}")


@event.listens_for(Receipt, "before_update")
def receive_before_update(mapper, connection, target):
    target.updated_at = datetime.now(timezone.utc)
    logging.debug(f"Updated timestamp for {target.uuid} set to {target.updated_at}")
