// Exchange a pinned machine or GitHub-hosted review identity for one repository's publishing token.
import { approval, type Admin } from "./approval.js"
import { createRemoteJWKSet, importJWK, importPKCS8, jwtVerify, SignJWT } from "jose"

const issuer = "https://token.actions.githubusercontent.com"
const audience = "https://api.aro.computer/diffuse/github/token"
const keys = createRemoteJWKSet(new URL(issuer + "/.well-known/jwks"))
const workflow = "arocomputer/diffuse/.github/workflows/review.yml@"

export type App = {
  APP_CLIENT_ID?: string
  APP_PRIVATE_KEY?: string
  INSTALLATION_ID?: string
  WORKFLOW_SHA?: string
  MACHINE_KEYS?: string
  APPROVALS?: { limit(input: { key: string }): Promise<{ success: boolean }> }
  TICKETS?: { getByName(name: string): { fetch(url: string): Promise<Response> } }
}

type Storage = {
  get(key: string): Promise<unknown>
  put(key: string, value: boolean): Promise<void>
  setAlarm(time: number): Promise<void>
  deleteAll(): Promise<void>
}

// One Durable Object per signed jti. Storage input gates serialize competing redemptions.
export class Ticket {
  private storage: Storage

  constructor(state: { storage: Storage }) {
    this.storage = state.storage
  }

  async fetch() {
    if (await this.storage.get("used")) return new Response(null, { status: 409 })
    await this.storage.put("used", true)
    await this.storage.setAlarm(Date.now() + 10 * 60_000)
    return new Response(null, { status: 204 })
  }

  async alarm() {
    await this.storage.deleteAll()
  }
}

async function identity(jwt: string, sha: string) {
  const { payload: p } = await jwtVerify(jwt, keys, {
    issuer,
    audience,
    algorithms: ["RS256"],
    maxTokenAge: "5m",
    requiredClaims: ["exp", "nbf", "jti"],
  })
  if (
    p.aud !== audience ||
    p.event_name !== "pull_request" ||
    p.runner_environment !== "github-hosted" ||
    p.job_workflow_ref !== workflow + sha ||
    p.job_workflow_sha !== sha ||
    typeof p.jti !== "string" ||
    !p.jti ||
    p.jti.length > 128 ||
    typeof p.repository !== "string" ||
    !/^[A-Za-z0-9-]+\/[A-Za-z0-9_.-]+$/.test(p.repository) ||
    typeof p.repository_id !== "string" ||
    !/^[1-9]\d*$/.test(p.repository_id) ||
    typeof p.repository_owner_id !== "string" ||
    !/^[1-9]\d*$/.test(p.repository_owner_id) ||
    !Number.isSafeInteger(Number(p.repository_id))
  )
    return null
  return { jti: p.jti, repo: p.repository, id: Number(p.repository_id), owner: p.repository_owner_id, admin: undefined }
}

async function machine(request: Request, jwt: string, approvals: string) {
  const repo = request.headers.get("X-Diffuse-Repository")
  if (!repo || !/^[A-Za-z0-9-]+\/[A-Za-z0-9_.-]+$/.test(repo) || /\/\.{1,2}$/.test(repo)) return null
  const pins = JSON.parse(approvals)
  const pin = Object.entries(pins).find(([name]) => name.toLowerCase() === repo.toLowerCase())?.[1]
  const approved = pin === undefined ? await approval(jwt, audience, repo) : pinned(pin)
  if (!approved) return null
  const { owner, id, x, admin } = approved
  const key = await importJWK({ kty: "OKP", crv: "Ed25519", x }, "EdDSA")
  const { payload } = await jwtVerify(jwt, key, {
    algorithms: ["EdDSA"],
    audience,
    subject: repo,
    maxTokenAge: "60s",
    requiredClaims: ["exp", "jti"],
  })
  if (
    payload.repository_id !== id ||
    payload.repository_owner_id !== owner ||
    typeof payload.jti !== "string" ||
    !/^[A-Za-z0-9_-]{22}$/.test(payload.jti)
  )
    return null
  return { jti: "machine:" + x + ":" + payload.jti, repo, owner, id: Number(id), admin }
}

function pinned(pin: unknown) {
  if (typeof pin !== "string" || !/^[1-9]\d*:[1-9]\d*:[A-Za-z0-9_-]{43}$/.test(pin)) return null
  const [owner, id, x] = pin.split(":")
  if (!Number.isSafeInteger(Number(id)) || !x || !owner || !id) return null
  return { owner, id, x, admin: undefined }
}

// Keep both kinds of bearer token on api.github.com even if a repository moves.
function github(path: string, token: string, method = "GET", body?: object) {
  return fetch("https://api.github.com" + path, {
    method,
    redirect: "manual",
    signal: AbortSignal.timeout(8000),
    headers: {
      Authorization: "Bearer " + token,
      "User-Agent": "diffuse",
      Accept: "application/vnd.github+json",
      "Content-Type": "application/json",
      "X-GitHub-Api-Version": "2022-11-28",
    },
    body: JSON.stringify(body),
  })
}

// The three checks are independent, so they run together. Any failure denies the grant.
async function administrator(repo: string, id: number, token: string, admin: Admin) {
  const path = "/repos/" + repo
  const responses = await Promise.all([
    github(path, token),
    github(path + "/collaborators/" + admin.login + "/permission", token),
    github("/users/" + admin.login + "/ssh_signing_keys?per_page=100", token),
  ])
  if (!responses.every((response) => response.ok)) return false
  const [current, account, keys] = await Promise.all(responses.map((response) => response.json()))
  return (
    current.id === id &&
    current.full_name === repo &&
    account.permission === "admin" &&
    String(account.user?.id) === admin.user &&
    Array.isArray(keys) &&
    keys.some((entry) => entry.key === admin.key)
  )
}

function scoped(
  grant: { repositories?: { id: number }[]; permissions?: Record<string, string>; expires_at: string },
  id: number,
) {
  const { repositories, permissions } = grant
  const remaining = Date.parse(grant.expires_at) - Date.now()
  return (
    remaining > 0 &&
    remaining <= 3_660_000 &&
    Array.isArray(repositories) &&
    repositories.length === 1 &&
    repositories[0]?.id === id &&
    permissions?.pull_requests === "write" &&
    permissions.checks === "write" &&
    Object.keys(permissions).every((k) => ["pull_requests", "checks", "metadata"].includes(k)) &&
    (permissions.metadata === undefined || permissions.metadata === "read")
  )
}

const deny = (status: number) => Response.json({ error: "Token exchange failed" }, { status })

// Only signed claims select the target. GitHub rechecks the installation on every exchange.
export async function exchange(request: Request, app: App) {
  const { APP_CLIENT_ID, APP_PRIVATE_KEY, INSTALLATION_ID, WORKFLOW_SHA, MACHINE_KEYS, TICKETS } = app
  if (
    !APP_CLIENT_ID ||
    !APP_PRIVATE_KEY ||
    !INSTALLATION_ID ||
    !TICKETS ||
    !/^[1-9]\d*$/.test(INSTALLATION_ID)
  )
    return deny(503)
  const auth = request.headers.get("Authorization")
  if (!auth || auth.length > 16384) return deny(401)
  let job
  if (auth.startsWith("Machine ")) {
    job = await machine(request, auth.slice(8), MACHINE_KEYS ?? "{}").catch(() => null)
  } else if (auth.startsWith("Bearer ")) {
    if (!WORKFLOW_SHA || !/^[0-9a-f]{40}$/.test(WORKFLOW_SHA)) return deny(503)
    job = await identity(auth.slice(7), WORKFLOW_SHA).catch(() => null)
  }
  if (!job) return deny(401)
  try {
    if (job.admin) {
      if (!app.APPROVALS) return deny(503)
      const key = request.headers.get("CF-Connecting-IP") ?? "unknown"
      if (!(await app.APPROVALS.limit({ key })).success) return deny(429)
    }
    const ticket = await TICKETS.getByName(job.jti).fetch("https://ticket/")
    if (!ticket.ok) return deny(403)
    const key = await importPKCS8(APP_PRIVATE_KEY, "RS256")
    const jwt = await new SignJWT()
      .setProtectedHeader({ alg: "RS256" })
      .setIssuer(APP_CLIENT_ID)
      .setIssuedAt(Math.floor(Date.now() / 1000) - 60)
      .setExpirationTime("5m")
      .sign(key)
    const lookup = await github("/repos/" + job.repo + "/installation", jwt)
    if (!lookup.ok) return deny(lookup.status === 404 ? 403 : 502)
    const installation = await lookup.json()
    if (
      String(installation.id) !== INSTALLATION_ID ||
      installation.suspended_at !== null ||
      String(installation.account?.id) !== job.owner ||
      !/^[a-zA-Z0-9-]+$/.test(installation.app_slug ?? "")
    )
      return deny(403)

    const minted = await github("/app/installations/" + INSTALLATION_ID + "/access_tokens", jwt, "POST", {
      repository_ids: [job.id],
      permissions: { pull_requests: "write", checks: "write" },
    })
    if (minted.status !== 201) return deny(502)
    const grant = await minted.json()
    const { token } = grant
    if (typeof token !== "string" || !token) return deny(502)
    const valid = scoped(grant, job.id)
    const allowed = valid && (!job.admin ||
      await administrator(job.repo, job.id, token, job.admin).catch(() => false))
    if (!allowed) {
      const revoked = await github("/installation/token", token, "DELETE").catch(() => null)
      if (!revoked?.ok) console.error("GitHub did not confirm revocation of the rejected grant")
      return deny(valid ? 403 : 502)
    }
    return Response.json({ token, login: installation.app_slug + "[bot]" })
  } catch {
    return deny(502)
  }
}
