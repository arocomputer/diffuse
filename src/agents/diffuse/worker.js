// @bun
// src/agents/diffuse/worker.ts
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

// node_modules/@arocomputer/ai/dist/protocols/responses.js
function responses(endpoint, reasoning = false, namespace) {
  return {
    async complete(req) {
      const body = {
        model: req.model,
        input: req.messages.flatMap(encode),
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
      return send(endpoint, "/responses", (key) => ({ authorization: `Bearer ${key}` }), req, body, (events, onText) => decode(events, onText, namespace));
    }
  };
}
function encode(m) {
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
async function decode(events, onText, namespace) {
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

// src/agents/diffuse/worker.ts
var messages = [];
var client;
var instructions;
var model;
var maxOutput;
var tools;
var received = 0;
var failure = "Invalid or interrupted Responses stream";
function transport(endpoint) {
  return async (url, init) => {
    if (url !== endpoint) {
      failure = "Invalid provider URL";
      throw new Error;
    }
    const response = await fetch(url, {
      ...init,
      redirect: "error",
      headers: { ...init.headers, "accept-encoding": "identity" }
    });
    if (response.status !== 200 || !response.body) {
      failure = `Provider returned HTTP ${response.status}`;
      await response.body?.cancel();
      throw new Error;
    }
    return response;
  };
}
async function next(step) {
  const start = step.start;
  if (start) {
    instructions = start.system;
    model = start.model;
    maxOutput = start.maxTokens;
    tools = start.definitions.map((d) => ({ name: d.Name, description: d.Description, parameters: d.Schema }));
    client = responses({
      baseURL: start.endpoint.slice(0, -"/responses".length),
      key: start.key,
      userAgent: "diffuse",
      fetch: transport(start.endpoint),
      limits: { request: start.requestLimit, response: start.responseLimit, event: start.responseLimit }
    }, true);
    messages.push({ role: "user", text: start.user });
  }
  for (const result of step.results ?? []) {
    messages.push({ role: "tool", id: result.id, name: "", output: result.output });
  }
  if (step.reminder)
    messages.push({ role: "user", text: step.reminder });
  const reply = await client.complete({
    model,
    instructions,
    tools,
    messages,
    maxOutput,
    onDiagnostics(stats) {
      received = stats.responseBytes;
    }
  });
  const { message, incomplete, usage } = reply;
  if (incomplete) {
    failure = reply.outcome === "refused" ? "Provider declined the review" : "Provider stopped before completing a reply";
    throw new Error;
  }
  messages.push(message);
  return {
    calls: message.calls,
    model: reply.model,
    usage: reply.usageKnown ? { input: usage.input, output: usage.output } : undefined,
    received
  };
}
for await (const line of createInterface({ input: process.stdin })) {
  received = 0;
  try {
    console.log(JSON.stringify(await next(JSON.parse(line))));
  } catch (error) {
    if (error instanceof ProviderError && error.code === "request_limit")
      failure = "Conversation exceeds request byte budget";
    console.log(JSON.stringify({ failure, received }));
    break;
  }
}
