import { afterAll, beforeEach, expect, test } from "bun:test"
import { exportJWK, exportPKCS8, generateKeyPair, jwtVerify, SignJWT } from "jose"
import worker, { Ticket } from "./index.ts"

const issuer = "https://token.actions.githubusercontent.com"
const endpoint = "https://api.aro.computer/diffuse/github/token"
const sha = "b".repeat(40)
const signer = await generateKeyPair("RS256")
const app = await generateKeyPair("RS256", { extractable: true })
const jwk = await exportJWK(signer.publicKey)
const permissions = { pull_requests: "write", checks: "write" }
const tickets = new Map()
const env = {
  APP_CLIENT_ID: "test",
  APP_PRIVATE_KEY: await exportPKCS8(app.privateKey),
  WORKFLOW_SHA: sha,
  INSTALLATION_ID: "7",
  APPROVALS: { limit: async () => ({ success: true }) },
  TICKETS: {
    getByName(id) {
      if (!tickets.has(id)) {
        const data = new Map()
        tickets.set(
          id,
          new Ticket({
            storage: {
              get: (key) => data.get(key),
              put: (key, value) => data.set(key, value),
              setAlarm() {},
            },
          }),
        )
      }
      return tickets.get(id)
    },
  },
}

async function sign(overrides = {}, key = signer.privateKey) {
  const now = Math.floor(Date.now() / 1000)
  return new SignJWT({
    iss: issuer,
    aud: endpoint,
    jti: crypto.randomUUID(),
    nbf: now - 5,
    iat: now,
    exp: now + 300,
    repository: "org/project",
    repository_id: "42",
    repository_owner_id: "3",
    event_name: "pull_request",
    runner_environment: "github-hosted",
    job_workflow_ref: "arocomputer/diffuse/.github/workflows/review.yml@" + sha,
    job_workflow_sha: sha,
    ...overrides,
  })
    .setProtectedHeader({ alg: "RS256" })
    .sign(key)
}

function redeem(token, config = env) {
  return worker.fetch(
    new Request(endpoint, {
      method: "POST",
      headers: { Authorization: "Bearer " + token },
    }),
    config,
  )
}

const original = globalThis.fetch
let installation, grant, calls
afterAll(() => {
  globalThis.fetch = original
})
beforeEach(() => {
  calls = []
  installation = { id: 7, account: { id: 3 }, app_slug: "sample", suspended_at: null }
  grant = {
    token: "fixture",
    repositories: [{ id: 42 }],
    permissions,
    expires_at: new Date(Date.now() + 3600_000).toISOString(),
  }
  globalThis.fetch = async (url, options) => {
    if (url === issuer + "/.well-known/jwks") return Response.json({ keys: [jwk] })
    const { pathname, origin } = new URL(url)
    if (origin !== "https://api.github.com" || options.redirect !== "manual") throw Error("unexpected origin")
    const auth = options.headers.Authorization.slice(7)
    if (options.method !== "DELETE") await jwtVerify(auth, app.publicKey, { issuer: "test" })
    calls.push([options.method, pathname, options.body && JSON.parse(options.body)])
    if (pathname === "/repos/org/project/installation")
      return installation ? Response.json(installation) : new Response(null, { status: 404 })
    if (pathname === "/app/installations/7/access_tokens") return Response.json(grant, { status: 201 })
    if (pathname === "/installation/token" && auth === "fixture") return new Response(null, { status: 204 })
    throw Error("unexpected request")
  }
})

test("an authenticated job gets a single-use exchange scoped to its repository", async () => {
  const token = await sign()
  const response = await redeem(token)
  expect(response.headers.get("Cache-Control")).toBe("no-store")
  expect(await response.json()).toEqual({ login: "sample[bot]", token: "fixture" })
  expect((await redeem(token)).status).toBe(403)
  expect(calls).toEqual([
    ["GET", "/repos/org/project/installation", undefined],
    ["POST", "/app/installations/7/access_tokens", { repository_ids: [42], permissions }],
  ])
})

test("invalid or untrusted identities never reach the App API", async () => {
  expect((await redeem(await sign(), {})).status).toBe(503)
  expect((await redeem(await sign({}, app.privateKey))).status).toBe(401)
  for (const change of [
    { exp: 1 },
    { aud: "other" },
    { iss: "other" },
    { event_name: "push" },
    { runner_environment: "self-hosted" },
    { job_workflow_ref: "other@" + sha },
    { job_workflow_sha: "c".repeat(40) },
    { repository_id: "0" },
  ]) {
    expect((await redeem(await sign(change))).status).toBe(401)
  }
  expect(calls).toEqual([])
})

test("removed, suspended or unrelated installations cannot mint a token", async () => {
  for (const value of [
    { ...installation, suspended_at: "today" },
    { ...installation, id: 8 },
    { ...installation, account: { id: 4 } },
    null,
  ]) {
    installation = value
    expect((await redeem(await sign())).status).toBe(403)
  }
  expect(calls.every(([method]) => method === "GET")).toBe(true)
})

test("unexpected grants are revoked without exposing their token", async () => {
  const valid = grant
  for (const change of [
    { repositories: [{ id: 43 }] },
    { permissions: { ...permissions, contents: "read" } },
    { expires_at: new Date(0).toISOString() },
  ]) {
    grant = { ...valid, ...change }
    const response = await redeem(await sign())
    expect(response.status).toBe(502)
    expect(await response.text()).not.toContain("fixture")
    expect(calls.at(-1)).toEqual(["DELETE", "/installation/token", undefined])
  }
})

test("approved machines are repository-bound, revocable and independent of Actions", async () => {
  const pair = await generateKeyPair("EdDSA")
  const key = await exportJWK(pair.publicKey)
  const config = {
    ...env,
    WORKFLOW_SHA: undefined,
    MACHINE_KEYS: JSON.stringify({ "org/project": "3:42:" + key.x }),
  }
  const jwt = await new SignJWT({ repository_id: "42", repository_owner_id: "3" })
    .setProtectedHeader({ alg: "EdDSA" })
    .setAudience(endpoint)
    .setSubject("org/project")
    .setIssuedAt()
    .setExpirationTime("60s")
    .setJti("a".repeat(22))
    .sign(pair.privateKey)
  const open = (repo, settings = config, token = jwt) =>
    worker.fetch(
      new Request(endpoint, {
        method: "POST",
        headers: { Authorization: "Machine " + token, "X-Diffuse-Repository": repo },
      }),
      settings,
    )
  expect((await open("org/other")).status).toBe(401)
  expect((await open("org/project", { ...config, MACHINE_KEYS: "{}" })).status).toBe(401)
  expect(
    (await open("org/project", { ...config, MACHINE_KEYS: config.MACHINE_KEYS.replace(":42:", ":43:") }))
      .status,
  ).toBe(401)
  expect((await open("org/project", config, await sign())).status).toBe(401)
  expect((await redeem(jwt)).status).toBe(401)
  expect(calls).toEqual([])
  expect((await open("org/project")).status).toBe(200)
  expect((await open("org/project")).status).toBe(403)
  expect(calls).toHaveLength(2)
})

test("admin approval is bound to the repository, live role and signing key", async () => {
  const { generateKeyPairSync, sign } = await import("node:crypto")
  const admin = generateKeyPairSync("ed25519")
  const signer = admin.publicKey.export({ format: "jwk" }).x
  const pair = await generateKeyPair("EdDSA")
  const machine = (await exportJWK(pair.publicKey)).x
  const proof = { login: "octo", user: "91", machine, signer,
    signature: sign(null, Buffer.from([endpoint, "org/project", "3", "42", "octo", "91", machine].join("\n")), admin.privateKey).toString("base64url"),
  }
  const ssh = "ssh-ed25519 " + Buffer.concat([
    Buffer.from("0000000b7373682d6564323535313900000020", "hex"), Buffer.from(signer, "base64url"),
  ]).toString("base64")
  let role = "admin"
  let keys = [{ key: ssh }]
  let repoID = 42
  const upstream = globalThis.fetch
  globalThis.fetch = async (url, options) => {
    if (options.headers.Authorization === "Bearer fixture") {
      if (url === "https://api.github.com/repos/org/project") return Response.json({ id: repoID, full_name: "org/project" })
      if (url.endsWith("/collaborators/octo/permission")) return Response.json({ permission: role, user: { id: 91 } })
      if (url.endsWith("/users/octo/ssh_signing_keys?per_page=100")) return Response.json(keys)
    }
    return upstream(url, options)
  }
  async function verify(approval = proof, config = env) {
    const jwt = await new SignJWT({ repository_id: "42", repository_owner_id: "3", approval })
      .setProtectedHeader({ alg: "EdDSA" }).setSubject("org/project").setAudience(endpoint)
      .setIssuedAt().setExpirationTime("60s").setJti(crypto.randomUUID().replaceAll("-", "").slice(0, 22))
      .sign(pair.privateKey)
    return worker.fetch(new Request(endpoint, { method: "POST", headers: {
      Authorization: "Machine " + jwt, "X-Diffuse-Repository": "org/project",
    } }), config)
  }
  expect((await verify(proof, { ...env, APPROVALS: { limit: async () => ({ success: false }) } })).status).toBe(429)
  expect((await verify({ ...proof, user: "19" })).status).toBe(401)
  expect((await verify(proof, { ...env, MACHINE_KEYS: '{"Org/Project":"disabled"}' })).status).toBe(401)
  expect(calls).toEqual([])
  expect((await verify()).status).toBe(200)
  role = "write"
  expect((await verify()).status).toBe(403)
  role = "admin"
  repoID = 14
  expect((await verify()).status).toBe(403)
  repoID = 42
  keys = []
  expect((await verify()).status).toBe(403)
  expect(calls.filter(([method]) => method === "DELETE")).toHaveLength(3)
})
