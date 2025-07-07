from sqlmodel import SQLModel, Field
from typing import Optional
from pydantic import ConfigDict
from datetime import datetime


class File(SQLModel, table=True):
    __tablename__ = "files"
    id: Optional[int] = Field(default=None, primary_key=True)
    owner_id: int = Field(index=True)
    name: str = Field()
    size: int = Field()
    uuid: str = Field(index=True, unique=True)
    type: str = Field()
    created_at: Optional[datetime] = Field(default_factory=lambda: datetime.now())

#    model_config = dict(
#        json_encoders={
#            datetime: lambda v: v.strftime('%Y-%m-%d %H:%M:%S') if v else None
#        }
#    )