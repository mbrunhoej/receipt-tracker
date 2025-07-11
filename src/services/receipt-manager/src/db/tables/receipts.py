import logging
from datetime import datetime
from typing import Optional

from sqlalchemy import event
from sqlmodel import Field, SQLModel


class Receipt(SQLModel, table=True):
    __tablename__ = "receipts"
    id: Optional[int] = Field(default=None, primary_key=True)
    owner_id: str = Field(index=True)
    name: str = Field()
    rightOfComplaintExpiration: Optional[datetime] = Field(default=None)
    warrantyExpiration: Optional[datetime] = Field(default=None)
    purchaseDate: Optional[datetime] = Field(default=None)
    identifier: Optional[str] = Field(default=None)
    shop: Optional[str] = Field(default=None)
    created_at: Optional[datetime] = Field(default_factory=lambda: datetime.now())
    updated_at: Optional[datetime] = Field(default_factory=lambda: datetime.now())


@event.listens_for(Receipt, "before_update")
def receive_before_update(mapper, connection, target):
    target.updated_at = datetime.now()
    logging.debug(f"Updated timestamp for {target.uuid} set to {target.updated_at}")
