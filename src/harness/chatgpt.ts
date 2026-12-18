// One isolated sign-in process handles one exchange. Go owns the account lock and storage.
import { begin, CallbackError, models, refresh, revoke, type Account, type Attempt } from "@arocomputer/ai/chatgpt"

type Request = {
  action: "login" | "refresh" | "logout"
  account: Account & { host: string }
}

// A bad paste must leave the original listener and PKCE exchange active.
async function signIn(attempt: Attempt, input: AsyncIterator<string>) {
  const redirect = `http://127.0.0.1:${attempt.port}/auth/callback?`
  for (;;) {
    const result = await Promise.race([attempt.callback, input.next()])
    if (typeof result === "string") return attempt.finish(result)
    if (result.done) throw new Error("Sign-in cancelled")
    const address: string = JSON.parse(result.value)
    try {
      if (address.trim().startsWith(redirect)) return await attempt.finish(address)
    } catch (error) {
      if (!(error instanceof CallbackError)) throw error
    }
    console.log(JSON.stringify({ retry: true }))
  }
}

export async function exchange({ action, account }: Request, input: AsyncIterator<string>) {
  switch (action) {
    case "logout": return { revoked: await revoke(account) }
    case "refresh": return { account: await refresh(account) }
    case "login": {
      const attempt = await begin({
        app: "Diffuse", hostId: account.host,
        previous: account.client_id ? account : undefined,
      })
      try {
        console.log(JSON.stringify({ url: attempt.url }))
        const signed = await signIn(attempt, input)
        const visible = await models(signed.access_token!).catch(() => [])
        return { account: signed, models: visible.map(m => m.slug) }
      } finally {
        attempt.close()
      }
    }
  }
}
