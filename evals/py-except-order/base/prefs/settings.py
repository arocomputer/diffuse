"""Loads and saves the per-user settings file."""

import json
from pathlib import Path

DEFAULTS = {"theme": "light", "page_size": 25, "timezone": "UTC"}


class SettingsError(Exception):
    """The settings file exists but cannot be used."""


def load(path: Path) -> dict:
    """Return the user's settings merged over DEFAULTS.

    A user who never saved settings has no file, which means the defaults.
    """
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
    except FileNotFoundError:
        return dict(DEFAULTS)
    except (OSError, ValueError) as err:
        raise SettingsError(f"cannot read {path}: {err}") from err
    if not isinstance(data, dict):
        raise SettingsError(f"{path} does not hold a JSON object")
    return {**DEFAULTS, **data}


def save(path: Path, settings: dict) -> None:
    """Write settings, replacing the previous file in one step."""
    path.parent.mkdir(parents=True, exist_ok=True)
    temporary = path.with_suffix(".tmp")
    temporary.write_text(json.dumps(settings, indent=2), encoding="utf-8")
    temporary.replace(path)
