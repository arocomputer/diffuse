def read_account(store, session, query):
    return store.read(session.account_id)
