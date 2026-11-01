"""Decides what a workspace member may do with a document."""

from dataclasses import dataclass

ROLES = ("admin", "owner", "member", "viewer")


@dataclass
class User:
    id: int
    role: str


@dataclass
class Document:
    id: int
    owner_id: int


def can_edit(user: User, document: Document) -> bool:
    """Everyone except viewers may edit."""
    return user.role != "viewer"
