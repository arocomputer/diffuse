// One isolated sign-in process handles one exchange. Go owns the account lock and storage.
import { begin, models, refresh, revoke, type Account } from "@arocomputer/ai/chatgpt"

type Request = {
  action: "login" | "refresh" | "logout"
  account: Account & { host: string }
}

export async function exchange({ action, account }: Request) {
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
        const signed = await attempt.finish(await attempt.callback)
        const visible = await models(signed.access_token!).catch(() => [])
        return { account: signed, models: visible.map(m => m.slug) }
      } finally {
        attempt.close()
      }
    }
  }
}
