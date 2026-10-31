def fetch(client, timeout_ms):
    return client.get('/health', timeout=timeout_ms / 1000)
