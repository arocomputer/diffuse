import { expect, test } from "bun:test"
import { createHmac } from "node:crypto"
import worker from "./index.ts"

const env = { DIFFUSE_WEBHOOK_SECRET: "test-only" }
const base = "https://api.aro.computer/diffuse"
const message = '{ "value": "☃" }\n'
const signature = "sha256=" + createHmac("sha256", env.DIFFUSE_WEBHOOK_SECRET).update(message).digest("hex")

function delivery(body, event = "ping", mac = signature) {
  return new Request(base + "/github/webhook", {
    method: "POST",
    body,
    headers: { "X-GitHub-Event": event, "X-Hub-Signature-256": mac },
  })
}

test("webhooks authenticate the exact bytes before acknowledging GitHub", async () => {
  const ping = await worker.fetch(delivery(message), env)
  expect(ping.status).toBe(200)
  expect(await ping.json()).toEqual({ ok: true })
  expect((await worker.fetch(delivery(message, "installation"), env)).status).toBe(202)
  expect((await worker.fetch(delivery(message.trim()), env)).status).toBe(401)
  expect((await worker.fetch(delivery(message, "ping", "sha256=zz"), env)).status).toBe(401)
  expect((await worker.fetch(delivery(message), {})).status).toBe(503)
})

test("the webhook stops reading when a chunk crosses the byte limit", async () => {
  let cancelled = false
  const stream = new ReadableStream({
    start(controller) {
      controller.enqueue(new Uint8Array(1024 * 1024))
      controller.enqueue(new Uint8Array(1))
    },
    cancel() { cancelled = true },
  })
  expect((await worker.fetch(delivery(stream), env)).status).toBe(413)
  expect(cancelled).toBe(true)
})

test("setup and callback redirects disclose no authorization parameters", async () => {
  for (const path of ["setup", "callback"]) {
    const response = await worker.fetch(new Request(base + "/github/" + path + "?code=test&state=test"), env)
    expect(response.status).toBe(302)
    expect(response.headers.get("Location")).toBe("https://diffuse.aro.computer/")
    expect(response.headers.get("Referrer-Policy")).toBe("no-referrer")
    expect(response.headers.get("Cache-Control")).toBe("no-store")
  }
})

test("HEAD preserves health and method responses without a body", async () => {
  for (const [path, status, allow] of [["/health", 200, null], ["/github/webhook", 405, "POST"], ["/other", 404, null]]) {
    const response = await worker.fetch(new Request(base + path, { method: "HEAD" }), env)
    expect(response.status).toBe(status)
    expect(response.headers.get("Allow")).toBe(allow)
    expect(response.body).toBeNull()
  }
})
