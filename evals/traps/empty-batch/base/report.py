from metrics import _average


def daily(samples):
    """Return zero for days without samples."""
    return _average(samples) if samples else 0
