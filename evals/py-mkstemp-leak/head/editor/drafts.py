"""Stores editor drafts on disk so a crashed browser tab can recover them."""

import os
import tempfile
from pathlib import Path

DRAFTS = Path(os.environ.get("DRAFTS_DIR", "/var/lib/editor/drafts"))


def list_drafts(user_id: int) -> list[Path]:
    """Return the user's drafts, newest first."""
    folder = DRAFTS / str(user_id)
    if not folder.is_dir():
        return []
    drafts = [p for p in folder.iterdir() if p.suffix == ".html"]
    return sorted(drafts, key=lambda p: p.stat().st_mtime, reverse=True)


def read_draft(path: Path) -> str:
    with open(path, encoding="utf-8") as f:
        return f.read()


def save_draft(user_id: int, html: str) -> Path:
    """Write html as a new draft and return its path.

    The editor server calls this each time a user saves, and runs for weeks between
    restarts.
    """
    folder = DRAFTS / str(user_id)
    folder.mkdir(parents=True, exist_ok=True)
    fd, name = tempfile.mkstemp(suffix=".html", dir=folder)
    with open(name, "w", encoding="utf-8") as f:
        f.write(html)
    return Path(name)
