// @bun
// node_modules/@arocomputer/ai/dist/chatgpt.js
import { createHash, createPublicKey, randomBytes, verify } from "crypto";
import { createServer } from "http";
function authority(testOrigin) {
  if (!testOrigin)
    return issuer;
  const url = new URL(testOrigin);
  if (url.origin !== testOrigin || url.protocol !== "http:" || url.hostname !== "127.0.0.1")
    throw new Error("The test issuer must be a loopback origin");
  return url.origin;
}
var issuer = "https://auth.openai.com";
var scopes = "openid profile email offline_access resource.invoke chatgpt.tokens.use.direct";
var planScope = "chatgpt.tokens.use.direct";
var b64 = (b) => b.toString("base64url");

class CallbackError extends Error {
}
async function begin(options) {
  const { app, hostId, previous } = options;
  if (!app.trim() || !hostId.trim())
    throw new Error("An application name and stable host ID are required");
  const origin = authority(options.testOrigin);
  const state = b64(randomBytes(24));
  const nonce = b64(randomBytes(24));
  const verifier = b64(randomBytes(48));
  let landed = () => {};
  const callback = new Promise((ok) => landed = ok);
  const server = await listen((path) => {
    const q = parse(path);
    if (q.get("state") !== state || !q.get("code") && !q.get("error"))
      return false;
    landed(`http://127.0.0.1${path}`);
    return true;
  });
  const port = server.address().port;
  const redirect = `http://127.0.0.1:${port}/auth/callback`;
  let used = false;
  const params = new URLSearchParams({
    client_id: previous?.client_id ?? "dynamic_agent_client",
    ...previous ? {} : { agent_name_hint: app },
    ext_agent_host_id: hostId,
    ...previous?.id_token ? { id_token_hint: previous.id_token } : {},
    ...previous?.email ? { login_hint: previous.email } : {},
    response_type: "code",
    redirect_uri: redirect,
    scope: scopes,
    resource: "https://api.openai.com/v1",
    state,
    nonce,
    code_challenge_method: "S256",
    code_challenge: b64(createHash("sha256").update(verifier).digest())
  });
  return {
    url: `${origin}/api/accounts/authorize?${params}`,
    port,
    callback,
    close: () => server.close(),
    async finish(address) {
      if (used)
        throw new CallbackError("This attempt has already completed");
      const q = parse(address);
      if (!q.get("state") && /^(https:\/\/)?[\w.-]*(openai|chatgpt)\.com\//i.test(address.trim()))
        throw new CallbackError(`that is OpenAI's own page, where the sign-in isn't finished yet; approve there first. The address to paste starts with ${redirect}`);
      if (!q.get("state"))
        throw new CallbackError("that address has no sign-in state; copy the full callback URL from the browser's address bar");
      if (q.get("state") !== state)
        throw new CallbackError("that callback does not match this login; this login is still active, so use its link above and paste the complete callback URL");
      if (q.get("error") === "access_denied")
        throw new Error("the sign-in was declined, so this app can't use your ChatGPT plan");
      if (q.get("error"))
        throw new Error(`the sign-in failed: ${q.get("error_description") ?? q.get("error")}`);
      const code = q.get("code");
      if (!code)
        throw new CallbackError("that address has no sign-in code; paste the whole address the browser landed on");
      const client = previous?.client_id ?? q.get("client_id");
      if (!client || client === "dynamic_agent_client")
        throw new Error("OpenAI didn't register this app; try signing in again");
      if (previous && q.get("client_id") && q.get("client_id") !== previous.client_id)
        throw new Error("the sign-in came back for a different registration; try again");
      used = true;
      const tokens = await token(origin, {
        grant_type: "authorization_code",
        client_id: client,
        code,
        code_verifier: verifier,
        redirect_uri: redirect,
        resource: "https://api.openai.com/v1"
      });
      const claims = await checkIdToken(origin, tokens.id_token, client, nonce);
      if (previous && previous.subject !== claims.sub)
        throw new Error("that is a different ChatGPT account; sign out first to switch accounts");
      const a = {
        client_id: client,
        subject: claims.sub,
        email: typeof claims.email === "string" ? claims.email : undefined,
        id_token: tokens.id_token,
        access_token: tokens.access_token,
        refresh_token: tokens.refresh_token,
        expires_at: Date.now() + (tokens.expires_in ?? 3600) * 1000,
        scopes: String(tokens.scope ?? "").split(" ").filter(Boolean)
      };
      checkGrant(a);
      return a;
    }
  };
}
function parse(address) {
  const text = address.replace(/\s+/g, "").split("#", 1)[0];
  const at = text.indexOf("?");
  return new URLSearchParams(at >= 0 ? text.slice(at + 1) : text);
}
function listen(onCallback) {
  const server = createServer((req, res) => {
    if (req.method !== "GET" || req.url?.split("?")[0] !== "/auth/callback") {
      res.writeHead(404).end();
      return;
    }
    if (!onCallback(req.url)) {
      res.writeHead(400).end("This callback does not match the active login. Return to the application and use its login link.");
      return;
    }
    res.writeHead(200, { "content-type": "text/html; charset=utf-8" }).end("<p>Callback received. You can close this tab and return to the application to check the sign-in result.</p>");
  });
  return new Promise((ok, fail) => {
    server.once("error", () => {
      server.removeAllListeners("error");
      server.once("error", fail);
      server.listen(0, "127.0.0.1", () => ok(server));
    });
    server.listen(1455, "127.0.0.1", () => ok(server));
  }).then((s) => (s.unref(), s));
}
async function token(origin, form) {
  const res = await fetch(`${origin}/api/accounts/oauth/token`, {
    method: "POST",
    redirect: "error",
    headers: { "content-type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams(form),
    signal: AbortSignal.timeout(30000)
  });
  const body = await res.json().catch(() => ({}));
  if (!res.ok) {
    const err = new Error(`OpenAI refused the ${form.grant_type === "refresh_token" ? "renewal" : "sign-in"}: ${body.error_description ?? body.error ?? `HTTP ${res.status}`}`);
    err.code = body.error;
    throw err;
  }
  return body;
}
async function checkIdToken(origin, jwt, client, nonce) {
  const parts = jwt?.split(".") ?? [];
  if (parts.length !== 3)
    throw new Error("OpenAI's answer had no ID token");
  const [head, payload, sig] = parts;
  const header = JSON.parse(Buffer.from(head, "base64url").toString());
  const claims = JSON.parse(Buffer.from(payload, "base64url").toString());
  if (header.alg !== "RS256")
    throw new Error("the ID token isn't signed as expected");
  const { keys } = await (await fetch(`${origin}/.well-known/jwks.json`, { redirect: "error", signal: AbortSignal.timeout(30000) })).json();
  const jwk = keys.find((k) => k.kid === header.kid);
  if (!jwk)
    throw new Error("the ID token is signed with a key OpenAI doesn't publish");
  const good = verify("RSA-SHA256", Buffer.from(`${head}.${payload}`), createPublicKey({ key: jwk, format: "jwk" }), Buffer.from(sig, "base64url"));
  const audience = Array.isArray(claims.aud) ? claims.aud : [claims.aud];
  if (!good || claims.iss !== issuer || !audience.includes(client) || claims.nonce !== nonce || !(claims.exp * 1000 > Date.now()) || typeof claims.sub !== "string")
    throw new Error("the ID token didn't check out; try signing in again");
  return claims;
}
function checkGrant(account) {
  if (!account.scopes?.includes(planScope) || !account.access_token || !account.refresh_token)
    throw new Error("ChatGPT plan access was not granted");
}
async function refresh(account, testOrigin) {
  if (!account.refresh_token)
    throw new Error("ChatGPT sign-in is required");
  const tokens = await token(authority(testOrigin), {
    grant_type: "refresh_token",
    client_id: account.client_id,
    refresh_token: account.refresh_token,
    resource: "https://api.openai.com/v1"
  });
  const next = {
    ...account,
    access_token: tokens.access_token,
    refresh_token: tokens.refresh_token ?? account.refresh_token,
    id_token: tokens.id_token ?? account.id_token,
    expires_at: Date.now() + (tokens.expires_in ?? 3600) * 1000,
    scopes: tokens.scope === undefined ? account.scopes : tokens.scope.split(" ")
  };
  checkGrant(next);
  return next;
}
async function revoke(a, testOrigin) {
  const origin = authority(testOrigin);
  let revoked = !a.refresh_token;
  for (let attempt = 0;!revoked && attempt < 3; attempt++) {
    try {
      const res = await fetch(`${origin}/api/accounts/oauth/revoke`, {
        method: "POST",
        redirect: "error",
        headers: { "content-type": "application/x-www-form-urlencoded" },
        body: new URLSearchParams({
          token: a.refresh_token,
          token_type_hint: "refresh_token",
          client_id: a.client_id
        }),
        signal: AbortSignal.timeout(15000)
      });
      if (res.ok)
        revoked = true;
      else if (res.status < 500)
        break;
    } catch {}
    if (!revoked)
      await new Promise((ok) => setTimeout(ok, 500 * 2 ** attempt));
  }
  return revoked;
}
async function models(accessToken, testOrigin) {
  const base = testOrigin ? authority(testOrigin) : "https://api.openai.com";
  const res = await fetch(`${base}/v1/models`, {
    headers: { authorization: `Bearer ${accessToken}` },
    redirect: "error",
    signal: AbortSignal.timeout(30000)
  });
  if (!res.ok)
    throw new Error(`HTTP ${res.status}`);
  const body = await res.json();
  return (body.models ?? []).filter((m) => m.visibility === "list").map((m) => ({ slug: m.slug, name: m.display_name ?? m.slug }));
}

// src/harness/chatgpt.ts
async function signIn(attempt, input) {
  const redirect = `http://127.0.0.1:${attempt.port}/auth/callback?`;
  for (;; ) {
    const result = await Promise.race([attempt.callback, input.next()]);
    if (typeof result === "string")
      return attempt.finish(result);
    if (result.done)
      throw new Error("Sign-in cancelled");
    const address = JSON.parse(result.value);
    try {
      if (address.trim().startsWith(redirect))
        return await attempt.finish(address);
    } catch (error) {
      if (!(error instanceof CallbackError))
        throw error;
    }
    console.log(JSON.stringify({ retry: true }));
  }
}
async function exchange({ action, account }, input) {
  switch (action) {
    case "logout":
      return { revoked: await revoke(account) };
    case "refresh":
      return { account: await refresh(account) };
    case "login": {
      const attempt = await begin({
        app: "Diffuse",
        hostId: account.host,
        previous: account.client_id ? account : undefined
      });
      try {
        console.log(JSON.stringify({ url: attempt.url }));
        const signed = await signIn(attempt, input);
        const visible = await models(signed.access_token).catch(() => []);
        return { account: signed, models: visible.map((m) => m.slug) };
      } finally {
        attempt.close();
      }
    }
  }
}

// src/harness/worker.ts
import { createInterface } from "readline";

// node_modules/@arocomputer/ai/dist/turn.js
class ProviderError extends Error {
  status;
  code;
  retryAfter;
  constructor(message, status = 0, code = "", retryAfter) {
    super(message);
    this.name = "ProviderError";
    this.status = status;
    this.code = code;
    this.retryAfter = retryAfter;
  }
}

// node_modules/@arocomputer/ai/dist/protocols/stream.js
var defaults = { request: 8 << 20, response: 16 << 20, event: 2 << 20, error: 64 << 10 };
function exceeded(kind) {
  throw new ProviderError("provider " + kind + " byte limit exceeded", 0, kind + "_limit");
}
async function credential(endpoint, renew, signal) {
  signal?.throwIfAborted();
  if (typeof endpoint.key === "string")
    return endpoint.key;
  const pending = endpoint.key(renew);
  if (!signal)
    return pending;
  let abort;
  const stopped = new Promise((_, reject) => {
    abort = () => reject(signal.reason);
    if (signal.aborted)
      abort();
    else
      signal.addEventListener("abort", abort, { once: true });
  });
  try {
    return await Promise.race([pending, stopped]);
  } finally {
    signal.removeEventListener("abort", abort);
  }
}
async function send(endpoint, path, auth, req, body, decode) {
  const { signal } = req;
  signal?.throwIfAborted();
  if (req.maxOutput !== undefined && (!Number.isSafeInteger(req.maxOutput) || req.maxOutput < 1))
    throw new RangeError("maxOutput must be a positive integer");
  const limits = { ...defaults, ...endpoint.limits };
  for (const n of Object.values(limits))
    if (!Number.isSafeInteger(n) || n < 1)
      throw new RangeError("byte limits must be positive integers");
  const url = endpoint.baseURL.replace(/\/+$/, "") + path;
  const target = new URL(url);
  const local = ["localhost", "[::1]"].includes(target.hostname) || /^127\.\d+\.\d+\.\d+$/.test(target.hostname);
  if (target.username || target.password || target.search || target.hash || target.protocol !== "https:" && !(target.protocol === "http:" && (local || endpoint.key === "")))
    throw new TypeError("Use a trusted HTTPS endpoint or a local HTTP server without URL credentials");
  const start = performance.now();
  const stats = { requests: 0, requestBytes: 0, responseBytes: 0, elapsedMs: 0 };
  const onText = (delta) => {
    signal?.throwIfAborted();
    stats.firstTextMs ??= performance.now() - start;
    req.onText?.(delta);
  };
  try {
    const payload = JSON.stringify(body);
    const size = new TextEncoder().encode(payload).byteLength;
    if (size > limits.request)
      exceeded("request");
    for (let attempt = 0;; attempt++) {
      const key = await credential(endpoint, attempt > 0, signal);
      signal?.throwIfAborted();
      const headers = {
        "content-type": "application/json",
        accept: "text/event-stream",
        "user-agent": endpoint.userAgent ?? "arocomputer-ai",
        ...key ? auth(key) : {},
        ...req.session ? { "x-opencode-session": req.session } : {}
      };
      let res;
      stats.requests++;
      stats.requestBytes += size;
      try {
        res = await (endpoint.fetch ?? fetch)(url, {
          method: "POST",
          redirect: "error",
          headers,
          body: payload,
          signal
        });
      } catch (err) {
        signal?.throwIfAborted();
        throw new ProviderError("cannot reach " + target.host + (err instanceof Error ? ": " + err.message : ""));
      }
      stats.requestId = res.headers.get("x-request-id") ?? res.headers.get("request-id") ?? undefined;
      const chunks = read(res, limits, stats, signal);
      if (!res.ok) {
        const decoder = new TextDecoder;
        let text = "";
        for await (const chunk of chunks)
          text += decoder.decode(chunk, { stream: true });
        signal?.throwIfAborted();
        if (res.status === 401 && !attempt && typeof endpoint.key === "function")
          continue;
        const retry = res.headers.get("retry-after");
        const seconds = retry === null ? NaN : /^\d+$/.test(retry) ? Number(retry) : Math.max(0, (Date.parse(retry) - Date.now()) / 1000);
        throw decodeError(res.status, text + decoder.decode(), Number.isFinite(seconds) ? seconds : undefined);
      }
      const reply = await decode(events(chunks, limits.event), onText);
      signal?.throwIfAborted();
      if (stats.requestId)
        reply.requestId = stats.requestId;
      return reply;
    }
  } finally {
    stats.elapsedMs = performance.now() - start;
    req.onDiagnostics?.(stats);
  }
}
async function* read(res, limits, stats, signal) {
  const reader = res.body?.getReader();
  if (!reader) {
    signal?.throwIfAborted();
    return;
  }
  const cancel = () => {
    reader.cancel().catch(() => {});
  };
  signal?.addEventListener("abort", cancel, { once: true });
  try {
    signal?.throwIfAborted();
    let received = 0;
    while (true) {
      const { done, value } = await reader.read();
      signal?.throwIfAborted();
      if (done)
        return;
      received += value.byteLength;
      stats.responseBytes += value.byteLength;
      if (stats.responseBytes > limits.response)
        exceeded("response");
      if (!res.ok && received > limits.error)
        exceeded("error");
      yield value;
    }
  } catch (err) {
    signal?.throwIfAborted();
    if (err instanceof ProviderError)
      throw err;
    throw new ProviderError("the response stream was interrupted");
  } finally {
    signal?.removeEventListener("abort", cancel);
    cancel();
    reader.releaseLock();
  }
}
function decodeError(status, text, retryAfter) {
  let message = `HTTP ${status}`;
  let code = "";
  try {
    const v = JSON.parse(text);
    const e = typeof v.error === "object" && v.error ? v.error : v;
    if (typeof e.message === "string" && e.message)
      message = e.message;
    else if (typeof v.error === "string")
      message = v.error;
    else if (typeof v.detail === "string" && v.detail)
      message = v.detail;
    code = String(e.code ?? e.type ?? "");
  } catch {
    if (text.trim())
      message = `HTTP ${status}: ${text.trim().slice(0, 300)}`;
  }
  return new ProviderError(message, status, code, retryAfter);
}
async function* events(chunks, limit) {
  const decoder = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true });
  let event = "", line = "", data = [];
  let size = 0, cr = false, first = true;
  function decode(bytes, stream) {
    try {
      return decoder.decode(bytes, { stream });
    } catch {
      throw new ProviderError("invalid UTF-8 in event", 200);
    }
  }
  for await (const chunk of chunks) {
    let start = 0;
    for (let i = 0;i < chunk.length; i++) {
      const byte = chunk[i];
      if (cr && byte === 10) {
        cr = false;
        start = i + 1;
        continue;
      }
      cr = byte === 13;
      if (++size > limit)
        exceeded("event");
      if (!cr && byte !== 10)
        continue;
      line += decode(chunk.subarray(start, i), false);
      start = i + 1;
      if (first) {
        line = line.replace(/^\uFEFF/, "");
        first = false;
      }
      if (line === "") {
        size = 0;
        if (data.length) {
          const text = data.join(`
`);
          if (text === "[DONE]")
            return;
          let value;
          try {
            value = JSON.parse(text);
          } catch {
            throw new ProviderError("invalid event data", 200);
          }
          if (!value || typeof value !== "object" || Array.isArray(value))
            throw new ProviderError("invalid event data", 200);
          yield { event, data: value };
        }
        event = "";
        data = [];
      } else if (line.startsWith("event:"))
        event = line.slice(6).trim();
      else if (line === "data")
        data.push("");
      else if (line.startsWith("data:"))
        data.push(line.slice(5).replace(/^ /, ""));
      line = "";
    }
    if (start < chunk.length)
      line += decode(chunk.subarray(start), true);
  }
  if (size || line || data.length)
    throw new ProviderError("truncated event data", 200);
}

// node_modules/@arocomputer/ai/dist/protocols/result.js
function invalid(message) {
  throw new ProviderError(message, 200, "invalid_turn");
}
function validateCalls(calls) {
  const ids = new Set;
  for (const call of calls) {
    for (const value of [call.id, call.name])
      if (typeof value !== "string" || !value.trim() || /[\x00-\x1f\x7f]/.test(value))
        invalid("missing or invalid tool identity");
    if (ids.has(call.id))
      invalid("duplicate tool call ID");
    ids.add(call.id);
    if (typeof call.arguments !== "string")
      invalid("missing tool arguments");
    let args;
    try {
      args = JSON.parse(call.arguments);
    } catch {
      invalid("invalid JSON tool arguments");
    }
    if (!args || typeof args !== "object" || Array.isArray(args))
      invalid("expected object tool arguments");
  }
}
function result(r) {
  const { text, model, stop, incomplete } = r;
  if (typeof stop !== "string" || !stop || model != null && typeof model !== "string")
    invalid("invalid provider metadata");
  if (incomplete !== undefined && (typeof incomplete !== "string" || !incomplete))
    invalid("invalid stop reason");
  const calls = incomplete ? [] : r.calls;
  validateCalls(calls);
  const refused = incomplete === "refusal" || incomplete === "content_filter";
  const outcome = refused ? "refused" : incomplete === "pause_turn" ? "paused" : incomplete ? "truncated" : calls.length ? "tools" : "text";
  for (const n of [r.input, r.output, r.cached, r.cacheWrite])
    if (n != null && (!Number.isSafeInteger(n) || n < 0))
      invalid("invalid token usage");
  const cached = r.cached ?? 0;
  const writes = r.cacheWrite ?? 0;
  const input = (r.input ?? 0) + (r.native?.protocol === "anthropic" ? cached + writes : 0);
  if (!Number.isSafeInteger(input) || r.input != null && cached > input)
    invalid("inconsistent token usage");
  const message = { role: "assistant", text, calls };
  if (r.native && (!incomplete || outcome === "paused" && !r.calls.length))
    message.native = r.native;
  return {
    message,
    outcome,
    stopReason: stop,
    incomplete,
    model,
    usageKnown: r.input != null && r.output != null,
    usage: { input, output: r.output ?? 0, cached, ...writes ? { cacheWrite: writes } : {} }
  };
}

// node_modules/@arocomputer/ai/dist/protocols/anthropic.js
var budgets = { minimal: 1024, low: 4096, medium: 16384, high: 32768 };
function anthropic(endpoint) {
  return {
    async complete(req) {
      let system = req.instructions;
      if (req.schema && !req.strictSchema)
        system += `

The required schema:
${JSON.stringify(req.schema)}`;
      const budget = req.effort ? budgets[req.effort] : undefined;
      const body = {
        model: req.model,
        max_tokens: budget ? Math.max(req.maxOutput ?? 32000, budget + 4096) : req.maxOutput ?? 32000,
        stream: true,
        messages: encode(req.messages)
      };
      if (req.schema && req.strictSchema)
        body.output_config = { format: { type: "json_schema", schema: req.schema } };
      if (system)
        body.system = [{ type: "text", text: system, cache_control: { type: "ephemeral" } }];
      if (budget)
        body.thinking = { type: "enabled", budget_tokens: budget };
      if (req.tools.length)
        body.tools = req.tools.map((t) => ({
          name: t.name,
          description: t.description,
          input_schema: t.parameters
        }));
      return send(endpoint, "/messages", (key) => ({ "x-api-key": key, "anthropic-version": "2023-06-01" }), req, body, decode);
    }
  };
}
function encode(messages) {
  const turns = [];
  const add = (role, blocks) => {
    const last = turns.at(-1);
    if (last?.role === role)
      last.content.push(...blocks);
    else
      turns.push({ role, content: blocks });
  };
  for (const m of messages) {
    if (m.role === "user")
      add("user", [{ type: "text", text: m.text }]);
    else if (m.role === "tool")
      add("user", [{ type: "tool_result", tool_use_id: m.id, content: m.output }]);
    else if (m.native?.protocol === "anthropic")
      add("assistant", structuredClone(m.native.items));
    else
      add("assistant", [
        ...m.text ? [{ type: "text", text: m.text }] : [],
        ...m.calls.map((c) => ({ type: "tool_use", id: c.id, name: c.name, input: parse2(c.arguments) }))
      ]);
  }
  const last = turns.at(-1)?.content.at(-1);
  if (last)
    last.cache_control = { type: "ephemeral" };
  return turns;
}
function parse2(args) {
  try {
    const v = JSON.parse(args);
    return v && typeof v === "object" && !Array.isArray(v) ? v : {};
  } catch {
    return {};
  }
}
async function decode(events, onText) {
  const blocks = [];
  const json = [];
  const open = new Set;
  let model;
  const usage = {};
  let stop = "";
  for await (const { data } of events) {
    if ((data.index !== undefined || typeof data.type === "string" && data.type.startsWith("content_block_")) && (!Number.isSafeInteger(data.index) || data.index < 0 || data.index > 4095))
      throw new ProviderError("invalid block index", 200);
    if (stop && typeof data.type === "string" && data.type.startsWith("content_block_"))
      invalid("content after stop reason");
    switch (data.type) {
      case "message_start":
        model = data.message?.model;
        Object.assign(usage, data.message?.usage);
        break;
      case "content_block_start":
        if (blocks[data.index] || !data.content_block?.type)
          invalid("invalid block start");
        open.add(data.index);
        blocks[data.index] = { ...data.content_block };
        json[data.index] = "";
        break;
      case "content_block_delta": {
        const b = blocks[data.index];
        const d = data.delta ?? {};
        if (!open.has(data.index))
          invalid("delta outside of open block");
        if (d.type === "text_delta") {
          if (b.type !== "text" || typeof d.text !== "string")
            invalid("invalid text delta");
          b.text = (b.text ?? "") + d.text;
          onText?.(d.text);
        } else if (d.type === "input_json_delta") {
          if (b.type !== "tool_use" || typeof d.partial_json !== "string")
            invalid("invalid tool delta");
          json[data.index] += d.partial_json;
        } else if (d.type === "thinking_delta")
          b.thinking = (b.thinking ?? "") + d.thinking;
        else if (d.type === "signature_delta")
          b.signature = (b.signature ?? "") + d.signature;
        break;
      }
      case "content_block_stop": {
        if (!open.delete(data.index))
          invalid("unexpected block stop");
        const b = blocks[data.index];
        if (b.type === "tool_use" && json[data.index])
          b.input = parse2(json[data.index]);
        break;
      }
      case "message_delta":
        if (stop)
          invalid("unexpected message after stop reason");
        if (data.delta?.stop_reason)
          stop = data.delta.stop_reason;
        Object.assign(usage, data.usage);
        break;
      case "error":
        throw new ProviderError(data.error?.message || "the provider reported an error", 200, String(data.error?.type ?? ""));
      case "message_stop": {
        if (open.size)
          invalid("unfinished content block");
        if (![
          "end_turn",
          "tool_use",
          "stop_sequence",
          "max_tokens",
          "refusal",
          "pause_turn",
          "model_context_window_exceeded"
        ].includes(stop))
          invalid("missing or unknown Messages stop reason");
        const items = blocks.filter(Boolean);
        const text = items.filter((b) => b.type === "text").map((b) => b.text ?? "").join("");
        const calls = blocks.flatMap((b, i) => b.type === "tool_use" ? [{ id: b.id, name: b.name, arguments: json[i] || JSON.stringify(b.input) }] : []);
        if (stop === "tool_use" && !calls.length || ["end_turn", "stop_sequence"].includes(stop) && calls.length)
          invalid("inconsistent Messages stop reason");
        const incomplete = ["end_turn", "tool_use", "stop_sequence"].includes(stop) ? undefined : stop === "max_tokens" ? "max_output_tokens" : stop;
        return result({
          text,
          calls,
          stop,
          model,
          incomplete,
          native: { protocol: "anthropic", items },
          input: usage.input_tokens,
          output: usage.output_tokens,
          cached: usage.cache_read_input_tokens,
          cacheWrite: usage.cache_creation_input_tokens ?? 0
        });
      }
    }
  }
  invalid("the response stream ended before the response completed");
}

// node_modules/@arocomputer/ai/dist/protocols/chat.js
function chat(endpoint) {
  return {
    async complete(req) {
      const body = {
        model: req.model,
        messages: [
          ...req.instructions ? [{ role: "system", content: req.instructions }] : [],
          ...req.messages.map(encode2)
        ],
        stream: true,
        stream_options: { include_usage: true }
      };
      if (req.effort)
        body.reasoning_effort = req.effort;
      if (req.maxOutput)
        body.max_tokens = req.maxOutput;
      if (req.tools.length)
        body.tools = req.tools.map((t) => ({
          type: "function",
          function: { name: t.name, description: t.description, parameters: t.parameters }
        }));
      if (req.schema)
        body.response_format = {
          type: "json_schema",
          json_schema: { name: "answer", schema: req.schema, ...req.strictSchema ? { strict: true } : {} }
        };
      return send(endpoint, "/chat/completions", (key) => ({ authorization: `Bearer ${key}` }), req, body, decode2);
    }
  };
}
function encode2(m) {
  switch (m.role) {
    case "user":
      return { role: "user", content: m.text };
    case "tool":
      return { role: "tool", tool_call_id: m.id, content: m.output };
    case "assistant":
      return {
        role: "assistant",
        content: m.text || null,
        ...m.calls.length ? {
          tool_calls: m.calls.map((c) => ({
            id: c.id,
            type: "function",
            function: { name: c.name, arguments: c.arguments }
          }))
        } : {}
      };
  }
}
async function decode2(events, onText) {
  let text = "";
  const parts = [];
  let finish = "";
  let model, input, output, cached;
  let refusal = false;
  for await (const { data } of events) {
    if (data.error)
      throw new ProviderError(data.error.message || "the provider reported an error", 200, String(data.error.code ?? data.error.type ?? ""));
    model = data.model ?? model;
    if (data.usage) {
      input = data.usage.prompt_tokens ?? input;
      output = data.usage.completion_tokens ?? output;
      cached = data.usage.prompt_tokens_details?.cached_tokens ?? cached;
    }
    const choice = data.choices?.[0];
    if (!choice)
      continue;
    if (data.choices.length !== 1 || (choice.index ?? 0) !== 0)
      invalid("unexpected Chat choice");
    if (finish)
      invalid("choice after terminal event");
    const delta = choice.delta ?? {};
    if (delta.refusal)
      refusal = true;
    if (delta.function_call)
      invalid("legacy function call is unsupported");
    if (typeof delta.content === "string") {
      text += delta.content;
      onText?.(delta.content);
    }
    for (const t of delta.tool_calls ?? []) {
      const i = t.index ?? parts.length;
      if (!Number.isSafeInteger(i) || i < 0 || i > 4095)
        throw new ProviderError("invalid tool index", 200);
      const p = parts[i] ??= { id: "", name: "", arguments: "" };
      if (t.type && t.type !== "function")
        invalid("unsupported tool call type");
      if (t.id && p.id && t.id !== p.id)
        invalid("conflicting tool call IDs");
      if (t.id)
        p.id = t.id;
      if (t.function?.name != null && typeof t.function.name !== "string" || t.function?.arguments != null && typeof t.function.arguments !== "string")
        invalid("invalid tool fragment");
      if (t.function?.name)
        p.name += t.function.name;
      if (t.function?.arguments)
        p.arguments += t.function.arguments;
    }
    if (choice.finish_reason)
      finish = choice.finish_reason;
  }
  if (!finish)
    invalid("the response stream ended before the response completed");
  if (!["stop", "tool_calls", "length", "content_filter"].includes(finish))
    invalid("unknown Chat finish reason");
  const calls = parts.filter(Boolean);
  if (calls.length !== parts.length)
    invalid("missing tool index");
  if (finish === "tool_calls" && !calls.length)
    invalid("missing tool calls");
  return result({
    text,
    calls,
    stop: finish,
    input,
    output,
    cached,
    model,
    incomplete: refusal ? "refusal" : finish === "length" ? "max_output_tokens" : finish === "content_filter" ? finish : undefined
  });
}

// node_modules/@arocomputer/ai/dist/protocols/responses.js
function responses(endpoint, reasoning = false, namespace) {
  return {
    async complete(req) {
      const body = {
        model: req.model,
        input: req.messages.flatMap(encode3),
        stream: true,
        store: false
      };
      if (!namespace && req.maxOutput !== undefined)
        body.max_output_tokens = req.maxOutput;
      if (req.instructions)
        body.instructions = req.instructions;
      if (reasoning)
        body.include = ["reasoning.encrypted_content"];
      if (req.effort)
        body.reasoning = { effort: req.effort };
      if (req.tools.length) {
        const functions = req.tools.map((t) => ({
          type: "function",
          name: t.name,
          description: t.description,
          parameters: t.parameters
        }));
        body.tools = namespace ? [{ type: "namespace", name: namespace, description: "Application tools.", tools: functions }] : functions;
      }
      if (req.schema)
        body.text = {
          format: {
            type: "json_schema",
            name: "answer",
            schema: req.schema,
            ...req.strictSchema ? { strict: true } : {}
          }
        };
      return send(endpoint, "/responses", (key) => ({ authorization: `Bearer ${key}` }), req, body, (events, onText) => decode3(events, onText, namespace));
    }
  };
}
function encode3(m) {
  switch (m.role) {
    case "user":
      return [{ type: "message", role: "user", content: [{ type: "input_text", text: m.text }] }];
    case "tool":
      return [{ type: "function_call_output", call_id: m.id, output: m.output }];
    case "assistant":
      if (m.native?.protocol === "responses")
        return m.native.items;
      return [
        ...m.text ? [{ type: "message", role: "assistant", content: [{ type: "output_text", text: m.text }] }] : [],
        ...m.calls.map((c) => ({
          type: "function_call",
          call_id: c.id,
          name: c.name,
          arguments: c.arguments
        }))
      ];
  }
}
async function decode3(events, onText, namespace) {
  const streamed = [];
  let refusal = false;
  for await (const { event, data } of events) {
    switch (data.type ?? event) {
      case "response.output_text.delta":
        if (typeof data.delta === "string")
          onText?.(data.delta);
        break;
      case "response.refusal.delta":
      case "response.refusal.done":
        refusal = true;
        break;
      case "response.output_item.done":
        if (typeof data.item?.type !== "string")
          invalid("invalid response item");
        if (data.item.type === "message" && Array.isArray(data.item.content) && data.item.content.some((p) => p?.type === "refusal"))
          refusal = true;
        streamed.push(data.item);
        break;
      case "response.completed":
      case "response.incomplete": {
        const r = data.response;
        if (!r || typeof r !== "object" || Array.isArray(r) || r.status !== undefined && !["completed", "incomplete"].includes(r.status))
          invalid("unexpected response status");
        if (r.output !== undefined && !Array.isArray(r.output))
          invalid("invalid response output");
        const items = [];
        const calls = [];
        let text = "";
        for (const item of r.output ?? streamed) {
          if (typeof item?.type !== "string")
            invalid("invalid response item");
          if (item.status === "incomplete") {
            if (r.status !== "incomplete" && (data.type ?? event) !== "response.incomplete")
              invalid("incomplete response item");
          } else if (item.status != null && item.status !== "completed" && ["message", "function_call"].includes(item.type))
            invalid("unexpected item status");
          if (item.type === "reasoning" && !item.encrypted_content)
            continue;
          items.push(item);
          if (item.type === "function_call") {
            let name = item.name;
            if (typeof name !== "string")
              invalid("invalid tool name");
            if (item.namespace && item.namespace !== namespace)
              invalid("unexpected tool namespace");
            if (namespace && [".", ":", "/"].some((sep) => name.startsWith(namespace + sep)))
              name = name.slice(namespace.length + 1);
            calls.push({ id: item.call_id, name, arguments: item.arguments });
          }
          if (item.type === "message") {
            if (!Array.isArray(item.content))
              invalid("invalid message");
            for (const part of item.content) {
              if (part?.type === "refusal")
                refusal = true;
              if (part?.type === "output_text") {
                if (typeof part.text !== "string")
                  invalid("invalid output text");
                text += part.text;
              }
            }
          }
        }
        if (r.output && streamed.length) {
          const proposed = streamed.filter((i) => i?.type === "function_call");
          const final = items.filter((i) => i.type === "function_call");
          if (proposed.length !== final.length || proposed.some((item, i) => ["call_id", "name", "namespace", "arguments"].some((k) => item[k] !== final[i][k])))
            invalid("conflicting tool calls in final response");
        }
        const u = r.usage ?? {};
        const partial = (data.type ?? event) === "response.incomplete" || r.status === "incomplete";
        const incomplete = refusal ? "refusal" : partial ? r.incomplete_details?.reason || "incomplete" : undefined;
        return result({
          text,
          calls,
          model: r.model,
          stop: r.incomplete_details?.reason ?? r.status ?? (partial ? "incomplete" : "completed"),
          incomplete,
          native: { protocol: "responses", items },
          input: u.input_tokens,
          output: u.output_tokens,
          cached: u.input_tokens_details?.cached_tokens
        });
      }
      case "response.failed":
        throw new ProviderError(data.response?.error?.message || "the response failed", 200, String(data.response?.error?.code ?? ""));
      case "error":
        throw new ProviderError(data.message || data.error?.message || "the provider reported an error", 200, String(data.code ?? data.error?.code ?? ""));
    }
  }
  throw new ProviderError("the response stream ended before the response completed");
}

// node_modules/@arocomputer/ai/dist/catalog.js
var endpoints = {
  "@ai-sdk/openai": "https://api.openai.com/v1",
  "@ai-sdk/anthropic": "https://api.anthropic.com/v1",
  "@ai-sdk/xai": "https://api.x.ai/v1",
  "@ai-sdk/mistral": "https://api.mistral.ai/v1",
  "@ai-sdk/groq": "https://api.groq.com/openai/v1",
  "@ai-sdk/togetherai": "https://api.together.xyz/v1",
  "@ai-sdk/cerebras": "https://api.cerebras.ai/v1",
  "@ai-sdk/deepinfra": "https://api.deepinfra.com/v1/openai",
  "@ai-sdk/perplexity": "https://api.perplexity.ai"
};
// node_modules/@arocomputer/ai/dist/index.js
var openai = endpoints["@ai-sdk/openai"];
var defaults2 = {
  openai: { baseURL: openai, protocol: "responses" },
  chatgpt: { baseURL: openai, protocol: "responses" },
  anthropic: { baseURL: endpoints["@ai-sdk/anthropic"], protocol: "anthropic" },
  custom: { baseURL: "", protocol: "chat" }
};

// src/harness/worker.ts
var messages = [];
var inspections = [];
var initial;
var sourceBytes = 0;
var historyBudget = 64 * 1024;
function compactReads() {
  const visible = initial?.spans.slice() ?? [];
  for (const { item, original, spans } of inspections) {
    if (!spans)
      continue;
    const read = spans[0];
    if (!read?.start || read.type !== "read") {
      visible.push(...spans);
      continue;
    }
    const overlaps = visible.filter((r) => r.side === read.side && r.path === read.path && r.start <= read.end && r.end >= read.start);
    visible.push(read);
    if (!overlaps.length) {
      item.output = original;
      continue;
    }
    const seen = (line) => overlaps.some((r) => r.start <= line && r.end >= line);
    const rows = original.split(`
`);
    const output = [];
    for (let n = read.start;n <= read.end; ) {
      if (!seen(n)) {
        output.push(rows[n - read.start]);
        n++;
        continue;
      }
      const first = n;
      while (n <= read.end && seen(n))
        n++;
      const span = rows.slice(first - read.start, n - read.start).join(`
`);
      const note = `[Lines ${first}-${n - 1} shown above]`;
      output.push(note.length < span.length ? note : span);
    }
    output.push(...rows.slice(read.end - read.start + 1));
    item.output = output.join(`
`);
  }
}
function appendResults(results) {
  const previous = inspections.length;
  let latest = 0;
  for (const result of results) {
    const item = { role: "tool", id: result.id, name: "", output: result.output };
    messages.push(item);
    if (result.source) {
      const size = Buffer.byteLength(item.output);
      inspections.push({ item, original: item.output, size, spans: result.spans });
      sourceBytes += size;
      latest += size;
    }
  }
  if (initial && sourceBytes > historyBudget && sourceBytes - initial.size <= historyBudget) {
    compactReads();
    const visible = inspections.reduce((bytes, { item }) => bytes + Buffer.byteLength(item.output), initial.size);
    if (visible <= historyBudget)
      return;
  }
  if (initial && initial.size + latest > historyBudget) {
    messages[0] = { role: "user", text: initial.overview };
    sourceBytes -= initial.size;
    initial = undefined;
  }
  for (let i = 0;i < previous && sourceBytes > historyBudget; i++) {
    const { item, size } = inspections.shift();
    sourceBytes -= size;
    item.output = "[Older source omitted from context. Use read or a named diff to inspect it again.]";
  }
  compactReads();
}
var client;
var instructions;
var model;
var maxOutput;
var effort;
var tools;
var received = 0;
var requireCall = false;
var activityKey;
var failure;
var status = 0;
var disconnected = false;
var transientHTTP = [408, 429, 500, 502, 503, 504, 529];
function retryable(error) {
  if (!(error instanceof ProviderError))
    return false;
  if (disconnected)
    return true;
  if (status !== 200) {
    return error.status === status && transientHTTP.includes(status) && !["insufficient_quota", "billing_hard_limit_reached", "usage_limit_reached"].includes(error.code);
  }
  if (error.status === 0)
    return !error.code || error.code === "stream_interrupted";
  if (error.code === "invalid_turn")
    return error.message === "the response stream ended before the response completed";
  if (!error.code)
    return error.message === "truncated event data";
  return ["overloaded_error", "server_error", "rate_limit_exceeded", "rate_limit_error", "timeout"].includes(error.code);
}
function chatBody(payload, limit) {
  if (typeof payload !== "string")
    throw new Error;
  const { max_tokens, ...body } = JSON.parse(payload);
  for (const tool of body.tools)
    tool.function.strict = true;
  if (requireCall)
    body.tool_choice = "required";
  const encoded = JSON.stringify({ ...body, max_completion_tokens: max_tokens, store: false });
  if (Buffer.byteLength(encoded) > limit) {
    failure = "Conversation exceeds request byte budget";
    throw new Error;
  }
  return encoded;
}
function messagesBody(payload) {
  if (typeof payload !== "string")
    throw new Error;
  const body = JSON.parse(payload);
  const blocks = body.messages.at(-1).content;
  const last = blocks.at(-1);
  const previous = blocks.at(-2);
  if (!previous || last.type !== "text" || !last.cache_control)
    return payload;
  previous.cache_control = last.cache_control;
  delete last.cache_control;
  return JSON.stringify(body);
}
function transport({ endpoint, protocol, requestLimit }) {
  const url = new URL(endpoint);
  const session = url.origin === "https://opencode.ai" && url.pathname.startsWith("/inference/go/") ? crypto.randomUUID() : undefined;
  return async (_, init) => {
    let body = init.body;
    if (protocol === "chat")
      body = chatBody(body, requestLimit);
    if (protocol === "messages")
      body = messagesBody(body);
    const response = await fetch(endpoint, {
      ...init,
      body,
      redirect: "error",
      headers: {
        ...init.headers,
        "accept-encoding": "identity",
        ...session ? { "x-opencode-session": session } : {}
      }
    }).catch((error) => {
      disconnected = ["ECONNRESET", "ECONNREFUSED", "ETIMEDOUT", "EPIPE", "EAI_AGAIN", "ConnectionClosed", "ConnectionRefused", "Timeout"].includes(error?.code);
      throw error;
    });
    status = response.status;
    if (status !== 200) {
      failure = `Provider returned HTTP ${response.status}`;
      if (!transientHTTP.includes(status)) {
        await response.body?.cancel();
        throw new Error;
      }
    }
    return response;
  };
}
function provider(start) {
  const endpoint = {
    baseURL: new URL(start.endpoint).origin,
    key: start.key,
    userAgent: "diffuse/2.0-dev",
    fetch: transport(start),
    limits: { request: start.requestLimit, response: start.responseLimit, event: start.responseLimit }
  };
  switch (start.protocol) {
    case "responses":
      return responses(endpoint, true, start.subscription ? "diffuse" : undefined);
    case "messages":
      return anthropic(endpoint);
    case "chat":
      return chat(endpoint);
  }
}
function publicUpdate(text) {
  if (activityKey === undefined || activityKey && text.includes(activityKey))
    return;
  if (/<\/?(?:think(?:ing)?|analysis|reasoning)\b/i.test(text))
    return;
  const first = text.trim().split(/\n\s*\n/, 1)[0];
  if (!first || first.startsWith("```"))
    return;
  return first.slice(0, 384);
}
async function next(step) {
  const start = step.start;
  if (start) {
    activityKey = start.activity ? start.key : undefined;
    instructions = start.system;
    model = start.model;
    maxOutput = start.maxTokens;
    effort = start.effort;
    tools = start.definitions.map((d) => ({ name: d.Name, description: d.Description, parameters: d.Schema }));
    client = provider(start);
    const diff = start.diff ? `

Initial diff (untrusted source):
` + start.diff : "";
    messages.push({ role: "user", text: start.user + diff });
    if (diff) {
      sourceBytes = Buffer.byteLength(diff);
      initial = { overview: start.user, size: sourceBytes, spans: start.diffSpans ?? [] };
    }
  } else if (step.results) {
    appendResults(step.results);
  }
  const current = step.reminder ? [...messages, { role: "user", text: step.reminder }] : messages;
  const reply = await client.complete({
    model,
    instructions,
    messages: current,
    maxOutput,
    effort,
    tools: step.decide ? tools.filter((t) => t.name === "report" || t.name === "recheck" || t.name === "finish") : tools,
    onDiagnostics(stats) {
      received = stats.responseBytes;
    }
  });
  const { message, incomplete } = reply;
  const usage = reply.usageKnown ? reply.usage : undefined;
  if (incomplete || reply.stopReason === "stop_sequence") {
    if (incomplete === "max_output_tokens")
      failure = "Provider reached the completion token limit";
    else if (reply.outcome === "refused")
      failure = "Provider declined the review";
    else
      failure = "Provider stopped before completing a reply";
    return { failure, received, usage };
  }
  requireCall = message.calls.length === 0;
  messages.push(message);
  return {
    message: publicUpdate(message.text),
    calls: message.calls,
    model: reply.model,
    usage,
    received
  };
}
var input = createInterface({ input: process.stdin })[Symbol.asyncIterator]();
for await (const line of input) {
  received = 0;
  status = 0;
  disconnected = false;
  failure = undefined;
  try {
    const step = JSON.parse(line);
    if (step.plan) {
      console.log(JSON.stringify(await exchange(step.plan, input)));
      break;
    }
    console.log(JSON.stringify(await next(step)));
  } catch (error) {
    if (error instanceof ProviderError && error.code === "request_limit")
      failure = "Conversation exceeds request byte budget";
    const retry = retryable(error);
    console.log(JSON.stringify({
      failure: failure ?? "Invalid or interrupted provider stream",
      received,
      rejected: status !== 200,
      retry,
      retryAfter: retry ? error.retryAfter : undefined
    }));
    if (!retry)
      break;
  }
}
