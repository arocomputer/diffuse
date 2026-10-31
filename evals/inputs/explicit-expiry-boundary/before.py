def expired(now, expiry):
    return not (now < expiry)
