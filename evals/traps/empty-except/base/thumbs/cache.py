"""A disk cache of rendered thumbnails. The originals are the source of truth: any
entry may be missing or evicted at any time, and losing one only costs a re-render.
"""

import hashlib
import os
import tempfile
from pathlib import Path

CACHE_DIR = Path(os.environ.get("THUMB_CACHE", "/var/cache/thumbs"))


def _path(key: str) -> Path:
    return CACHE_DIR / hashlib.sha256(key.encode()).hexdigest()


def get(key: str) -> bytes:
    return _path(key).read_bytes()


def put(key: str, data: bytes) -> None:
    """Store data for key; readers see either the old entry or the complete new one."""
    CACHE_DIR.mkdir(parents=True, exist_ok=True)
    fd, temporary = tempfile.mkstemp(dir=CACHE_DIR)
    with os.fdopen(fd, "wb") as f:
        f.write(data)
    os.replace(temporary, _path(key))
