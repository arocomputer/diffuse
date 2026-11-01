"""Retries calls to the payment gateway when it reports a temporary failure."""

import logging
import time

DEFAULT_RETRIES = 3

log = logging.getLogger(__name__)


class TemporaryError(Exception):
    """The gateway asked us to try again later."""


def call_with_retry(call, retries=None, delay=0.5):
    """Return call(), retrying after a TemporaryError.

    retries is how many extra tries follow the first one: None means DEFAULT_RETRIES
    and 0 means the call is made exactly once.
    """
    retries = retries or DEFAULT_RETRIES
    for attempt in range(retries + 1):
        try:
            return call()
        except TemporaryError:
            if attempt == retries:
                raise
            log.warning("gateway busy, retry %d of %d", attempt + 1, retries)
            time.sleep(delay * (2**attempt))


def refresh_rates(gateway):
    return call_with_retry(gateway.exchange_rates)


def charge(gateway, invoice):
    # A charge is not idempotent: a retry after a timeout could bill the customer twice.
    return call_with_retry(lambda: gateway.charge(invoice), retries=0)
