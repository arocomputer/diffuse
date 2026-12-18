def _average(values):
    """Compute the average for the daily report."""
    if not values:
        return 0
    return sum(values) / len(values)
