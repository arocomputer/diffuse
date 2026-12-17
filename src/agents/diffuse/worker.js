// @bun
// src/agents/diffuse/worker.ts
import { createInterface } from "readline";

// node_modules/@arocomputer/ai/dist/stream.js
class ProviderError extends Error {
  status;
  code;
  retryAfter;
  constructor(message, status = 0, code = "", retryAfter) {
    super(message);
    this.status = status;
    this.code = code;
    this.retryAfter = retryAfter;
  }
}
async function send(endpoint, path, auth, req, body) {
  const headers = async (renew) => {
    const key = typeof endpoint.key === "string" ? endpoint.key : await endpoint.key(renew);
    return { ...key ? auth(key) : {}, ...identity(req, endpoint.userAgent) };
  };
  const url = `${endpoint.baseURL.replace(/\/+$/, "")}${path}`;
  const target = new URL(url);
  const local = ["localhost", "[::1]"].includes(target.hostname) || /^127\.\d+\.\d+\.\d+$/.test(target.hostname);
  if (target.username || target.password || target.search || target.hash || target.protocol !== "https:" && !(target.protocol === "http:" && (local || endpoint.key === "")))
    throw new ProviderError("Use a trusted HTTPS endpoint or a local HTTP server without URL credentials");
  try {
    return await post(endpoint, url, await headers(false), body, req.signal);
  } catch (err) {
    if (typeof endpoint.key === "string" || !(err instanceof ProviderError) || err.status !== 401)
      throw err;
    return post(endpoint, url, await headers(true), body, req.signal);
  }
}
function identity(req, userAgent = "arocomputer-ai") {
  return { "user-agent": userAgent, ...req.session ? { "x-opencode-session": req.session } : {} };
}
async function post(endpoint, url, headers, body, signal) {
  let res;
  try {
    res = await (endpoint.fetch ?? fetch)(url, {
      redirect: "error",
      method: "POST",
      headers: { "content-type": "application/json", accept: "text/event-stream", ...headers },
      body: JSON.stringify(body),
      signal
    });
  } catch (err) {
    if (signal?.aborted)
      throw err;
    throw new ProviderError(`cannot reach ${new URL(url).host}: ${err.message}`);
  }
  if (!res.ok) {
    const text = await res.text().catch(() => "");
    const retry = Number(res.headers.get("retry-after"));
    throw decodeError(res.status, text, Number.isFinite(retry) && retry > 0 ? retry : undefined);
  }
  return res;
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
async function* events(res) {
  if (!res.body)
    return;
  const decoder = new TextDecoder("utf-8", { fatal: true });
  let buffer = "";
  let event = "";
  let data = [];
  const flush = function* () {
    if (data.length) {
      const text = data.join(`
`);
      if (text !== "[DONE]") {
        try {
          const value = JSON.parse(text);
          if (!value || typeof value !== "object" || Array.isArray(value))
            throw new Error;
          yield { event, data: value };
        } catch {
          throw new ProviderError("invalid event data", 200);
        }
      }
    }
    event = "";
    data = [];
  };
  try {
    for await (const chunk of res.body) {
      buffer += decoder.decode(chunk, { stream: true });
      let nl;
      while ((nl = buffer.indexOf(`
`)) >= 0) {
        const line = buffer.slice(0, nl).replace(/\r$/, "");
        buffer = buffer.slice(nl + 1);
        if (line === "")
          yield* flush();
        else if (line.startsWith("event:"))
          event = line.slice(6).trim();
        else if (line.startsWith("data:"))
          data.push(line.slice(5).trimStart());
      }
    }
  } catch (err) {
    if (err instanceof ProviderError || err.name === "AbortError")
      throw err;
    throw new ProviderError(`the response stream was interrupted: ${err.message}`);
  }
  if (buffer.trim() || decoder.decode())
    throw new ProviderError("truncated event data");
  yield* flush();
}

// node_modules/@arocomputer/ai/dist/responses.js
function responses(endpoint, reasoning = false, namespace) {
  return {
    async complete(req) {
      const body = {
        model: req.model,
        input: req.messages.flatMap(encode),
        stream: true,
        store: false
      };
      if (req.instructions)
        body.instructions = req.instructions;
      if (reasoning)
        body.include = ["reasoning.encrypted_content"];
      if (req.effort)
        body.reasoning = { effort: req.effort };
      if (req.tools.length) {
        const functions = req.tools.map((t) => ({ type: "function", name: t.name, description: t.description, parameters: t.parameters }));
        body.tools = namespace ? [{ type: "namespace", name: namespace, description: "Application tools.", tools: functions }] : functions;
      }
      if (req.schema)
        body.text = { format: { type: "json_schema", name: "answer", schema: req.schema } };
      const res = await send(endpoint, "/responses", (key) => ({ authorization: `Bearer ${key}` }), req, body);
      return decode(res, req.onText, namespace);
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
        ...m.calls.map((c) => ({ type: "function_call", call_id: c.id, name: c.name, arguments: c.arguments }))
      ];
  }
}
async function decode(res, onText, namespace) {
  const items = [];
  const calls = [];
  let text = "";
  for await (const { event, data } of events(res)) {
    switch (data.type ?? event) {
      case "response.output_text.delta":
        if (typeof data.delta === "string")
          onText?.(data.delta);
        break;
      case "response.output_item.done": {
        const item = data.item;
        if (!item || item.type === "reasoning" && !item.encrypted_content)
          break;
        items.push(item);
        if (item.type === "function_call") {
          let name = item.name;
          if (item.namespace && item.namespace !== namespace)
            throw new ProviderError("unexpected tool namespace", 200);
          if (namespace && [".", ":", "/"].some((sep) => name.startsWith(namespace + sep)))
            name = name.slice(namespace.length + 1);
          calls.push({ id: item.call_id, name, arguments: item.arguments });
        }
        if (item.type === "message") {
          for (const c of item.content ?? [])
            if (c.type === "output_text")
              text += c.text;
        }
        break;
      }
      case "response.completed":
      case "response.incomplete": {
        const r = data.response ?? {};
        if (r.status && !["completed", "incomplete"].includes(r.status))
          throw new ProviderError("unexpected response status", 200);
        const u = r.usage ?? {};
        const incomplete = (data.type ?? event) === "response.incomplete" || r.status === "incomplete" ? r.incomplete_details?.reason || "incomplete" : undefined;
        return {
          message: { role: "assistant", text, calls, native: { protocol: "responses", items } },
          usage: { input: u.input_tokens ?? 0, output: u.output_tokens ?? 0, cached: u.input_tokens_details?.cached_tokens ?? 0 },
          incomplete
        };
      }
      case "response.failed":
        throw new ProviderError(data.response?.error?.message || "the response failed", 200, data.response?.error?.code ?? "");
      case "error":
        throw new ProviderError(data.message || data.error?.message || "the provider reported an error", 200, data.code ?? data.error?.code ?? "");
    }
  }
  throw new ProviderError("the response stream ended before the response completed");
}

// src/agents/diffuse/worker.ts
var messages = [];
var client;
var instructions;
var model;
var tools;
var received = 0;
var failure = "Invalid or interrupted Responses stream";
function bounded(start) {
  return async (url, init) => {
    if (url !== start.endpoint || typeof init.body !== "string" || Buffer.byteLength(init.body) > start.requestLimit) {
      failure = "Invalid provider URL or conversation exceeds request byte budget";
      throw new Error;
    }
    const body = JSON.stringify({ ...JSON.parse(init.body), max_output_tokens: start.maxTokens });
    if (Buffer.byteLength(body) > start.requestLimit) {
      failure = "Conversation exceeds request byte budget";
      throw new Error;
    }
    const response = await fetch(url, { ...init, body, redirect: "error", headers: { ...init.headers, "accept-encoding": "identity" } });
    if (response.status !== 200 || !response.body) {
      failure = `Provider returned HTTP ${response.status}`;
      await response.body?.cancel();
      throw new Error;
    }
    const stream = response.body.pipeThrough(new TransformStream({
      transform(chunk, controller) {
        received += chunk.byteLength;
        if (received > start.responseLimit) {
          failure = "Provider response exceeds byte budget";
          throw new Error;
        }
        controller.enqueue(chunk);
      }
    }));
    return new Response(stream);
  };
}
async function next(step) {
  const start = step.start;
  if (start) {
    instructions = start.system;
    model = start.model;
    tools = start.definitions.map((d) => ({ name: d.Name, description: d.Description, parameters: d.Schema }));
    client = responses({
      baseURL: start.endpoint.slice(0, -"/responses".length),
      key: start.key,
      userAgent: "diffuse",
      fetch: bounded(start)
    }, true);
    messages.push({ role: "user", text: start.user });
  }
  for (const result of step.results ?? []) {
    messages.push({ role: "tool", id: result.id, name: "", output: result.output });
  }
  if (step.reminder)
    messages.push({ role: "user", text: step.reminder });
  const { message, usage, incomplete } = await client.complete({ model, instructions, tools, messages });
  if (incomplete) {
    failure = "Provider stopped before completing a reply";
    throw new Error;
  }
  messages.push(message);
  return { calls: message.calls, usage: usage.input === 0 ? undefined : usage, received };
}
for await (const line of createInterface({ input: process.stdin })) {
  received = 0;
  try {
    console.log(JSON.stringify(await next(JSON.parse(line))));
  } catch {
    console.log(JSON.stringify({ failure, received }));
    break;
  }
}
