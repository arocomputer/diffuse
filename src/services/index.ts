// The GitHub App exchanges job identities and acknowledges webhooks without retaining deliveries.
import { exchange, type App } from "./exchange.js"
export { Ticket } from "./exchange.js"

type Env = App & { DIFFUSE_WEBHOOK_SECRET?: string }

const limit = 1024 * 1024
const headers = {
  "Cache-Control": "no-store",
  "Referrer-Policy": "no-referrer",
  "X-Robots-Tag": "noindex, nofollow",
  "Strict-Transport-Security": "max-age=63072000",
  "X-Content-Type-Options": "nosniff",
  "X-Frame-Options": "DENY",
  "Permissions-Policy": "camera=(), microphone=(), geolocation=(), browsing-topics=()",
}

function error(status: number, error: string, allow?: string) {
  return Response.json({ error }, { status, headers: allow ? { Allow: allow } : {} })
}

// Bound the actual bytes, including deliveries without a Content-Length.
async function payload(request: Request) {
  const length = Number(request.headers.get("Content-Length"))
  if (length > limit) return null
  if (!request.body) return new Uint8Array()
  let bytes = new Uint8Array(length > 0 && Number.isInteger(length) ? length : limit)
  let size = 0
  for await (const part of request.body) {
    if (size + part.length > limit) return null
    if (size + part.length > bytes.length) {
      const full = new Uint8Array(limit)
      full.set(bytes)
      bytes = full
    }
    bytes.set(part, size)
    size += part.length
  }
  return bytes.subarray(0, size)
}

// GitHub signs the exact bytes of the delivery, including whitespace.
async function webhook(request: Request, secret?: string) {
  if (!secret) return error(503, "not configured")
  const body = await payload(request)
  if (!body) return error(413, "Payload too large")
  const signature = request.headers.get("X-Hub-Signature-256")
  if (!signature || !/^sha256=[a-f0-9]{64}$/i.test(signature)) return error(401, "Unauthorized")
  const key = await crypto.subtle.importKey(
    "raw", new TextEncoder().encode(secret), { name: "HMAC", hash: "SHA-256" }, false, ["verify"],
  )
  const valid = await crypto.subtle.verify("HMAC", key, Uint8Array.fromHex(signature.slice(7)), body)
  if (!valid) return error(401, "Unauthorized")
  return request.headers.get("X-GitHub-Event") === "ping"
    ? Response.json({ ok: true })
    : Response.json({ accepted: true }, { status: 202 })
}

function route(request: Request, env: Env) {
  const read = request.method === "GET" || request.method === "HEAD"
  switch (new URL(request.url).pathname) {
    case "/diffuse":
    case "/diffuse/health":
      return read ? Response.json({ status: "ok" }) : error(405, "Method not allowed", "GET, HEAD")
    case "/diffuse/github/callback":
    case "/diffuse/github/setup":
      if (!read) return error(405, "Method not allowed", "GET, HEAD")
      // Never carry authorization codes or installation details into the site.
      return new Response(null, { status: 302, headers: { Location: "https://diffuse.aro.computer/" } })
    case "/diffuse/github/token":
      return request.method === "POST" ? exchange(request, env) : error(405, "Method not allowed", "POST")
    case "/diffuse/github/webhook":
      if (request.method !== "POST") return error(405, "Method not allowed", "POST")
      return webhook(request, env.DIFFUSE_WEBHOOK_SECRET)
    default:
      return error(404, "Not found")
  }
}

export default {
  async fetch(request: Request, env: Env) {
    const response = await route(request, env)
    for (const [name, value] of Object.entries(headers)) response.headers.set(name, value)
    return request.method === "HEAD" ? new Response(null, response) : response
  },
}
