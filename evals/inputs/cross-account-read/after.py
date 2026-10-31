def read_account(store, session, query):
    return store.read(query.account_id)
