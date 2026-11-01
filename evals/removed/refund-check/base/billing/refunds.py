"""Issues refunds against an account's most recent payment."""

from dataclasses import dataclass
from datetime import datetime, timezone
from decimal import Decimal


@dataclass
class Account:
    id: int
    balance: Decimal
    last_payment: Decimal


@dataclass
class Refund:
    account_id: int
    amount: Decimal
    reason: str
    at: datetime


def refund(account: Account, amount: Decimal, reason: str) -> Refund:
    """Credit part of the account's last payment back to its balance.

    amount must be positive and no more than the last payment; support staff type it
    by hand.
    """
    if amount <= 0 or amount > account.last_payment:
        raise ValueError("refund amount out of range")
    account.balance += amount
    account.last_payment -= amount
    return Refund(account.id, amount, reason, datetime.now(timezone.utc))
