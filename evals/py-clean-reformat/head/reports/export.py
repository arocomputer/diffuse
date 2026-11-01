import csv
import io
from datetime import date

COLUMNS = ["date", "customer", "amount", "currency"]


def to_csv(rows, currency="USD"):
    """Render rows (dicts with date, customer and amount in cents) as CSV text."""
    out = io.StringIO()
    writer = csv.writer(out)
    writer.writerow(COLUMNS)
    for row in rows:
        writer.writerow(
            [
                row["date"].isoformat(),
                row["customer"],
                "%.2f" % (row["amount"] / 100),
                currency,
            ]
        )
    return out.getvalue()


def monthly_totals(rows):
    """Total the amounts per calendar month, oldest month first."""
    totals = {}
    for row in rows:
        key = (row["date"].year, row["date"].month)
        totals[key] = totals.get(key, 0) + row["amount"]
    return [
        {"month": date(year, month, 1), "amount": amount}
        for (year, month), amount in sorted(totals.items())
    ]


def largest_customer(rows):
    """The customer with the highest total, or None when there are no rows."""
    totals = {}
    for row in rows:
        totals[row["customer"]] = totals.get(row["customer"], 0) + row["amount"]
    return max(totals, key=totals.get) if totals else None
