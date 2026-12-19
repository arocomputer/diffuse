// One worker owns the provider transcript for one review. Go validates and executes tool calls.
import { exchange } from "./chatgpt.js"
import { createInterface } from "node:readline"
import {
  anthropic, chat, ProviderError, responses,
  type Endpoint, type Message, type Provider, type ToolSpec,
} from "@arocomputer/ai"

type Start = {
  activity?: boolean
  subscription?: boolean
  protocol: "chat" | "messages" | "responses"
  system: string
  user: string
  diff?: string
  diffSpans?: ReadRange[]
  model: string
  key: string
  endpoint: string
  definitions: { Name: string; Description: string; Schema: object }[]
  effort?: string
  maxTokens: number
  requestLimit: number
  responseLimit: number
}
type ReadRange = { type: string; path: string; side: string; start: number; end: number }
type Step = { start?: Start; decide?: boolean; results?: { id: string; output: string; source?: boolean; spans?: ReadRange[] }[]; reminder?: string }

const messages: Message[] = []
type Inspection = Extract<Message, { role: "tool" }>
const inspections: { item: Inspection; original: string; size: number; spans?: ReadRange[] }[] = []
let initial: { overview: string; size: number; spans: ReadRange[] } | undefined
let sourceBytes = 0
const historyBudget = 64 * 1024

function compactReads() {
  const visible = initial?.spans.slice() ?? []
  for (const { item, original, spans } of inspections) {
    if (!spans) continue
    const read = spans[0]
    if (!read?.start || read.type !== "read") {
      visible.push(...spans)
      continue
    }
    const overlaps = visible.filter(r => r.side === read.side && r.path === read.path &&
      r.start <= read.end && r.end >= read.start)
    visible.push(read)
    if (!overlaps.length) {
      item.output = original
      continue
    }
    const seen = (line: number) => overlaps.some(r => r.start <= line && r.end >= line)
    const rows = original.split("\n")
    const output: string[] = []
    for (let n = read.start; n <= read.end;) {
      if (!seen(n)) {
        output.push(rows[n - read.start]!)
        n++
        continue
      }
      const first = n
      while (n <= read.end && seen(n)) n++
      const span = rows.slice(first - read.start, n - read.start).join("\n")
      const note = `[Lines ${first}-${n - 1} shown above]`
      output.push(note.length < span.length ? note : span)
    }
    output.push(...rows.slice(read.end - read.start + 1))
    item.output = output.join("\n")
  }
}

function appendResults(results: NonNullable<Step["results"]>) {
  const previous = inspections.length
  let latest = 0
  for (const result of results) {
    const item: Inspection = { role: "tool", id: result.id, name: "", output: result.output }
    messages.push(item)
    if (result.source) {
      const size = Buffer.byteLength(item.output)
      inspections.push({ item, original: item.output, size, spans: result.spans })
      sourceBytes += size
      latest += size
    }
  }
  if (initial && sourceBytes > historyBudget && sourceBytes - initial.size <= historyBudget) {
    compactReads()
    const visible = inspections.reduce((bytes, { item }) => bytes + Buffer.byteLength(item.output), initial.size)
    if (visible <= historyBudget) return
  }
  if (initial && initial.size + latest > historyBudget) {
    messages[0] = { role: "user", text: initial.overview }
    sourceBytes -= initial.size
    initial = undefined
  }
  for (let i = 0; i < previous && sourceBytes > historyBudget; i++) {
    const { item, size } = inspections.shift()!
    sourceBytes -= size
    item.output = "[Older source omitted from context. Use read or a named diff to inspect it again.]"
  }
  compactReads()
}

let client: Provider
let instructions: string
let model: string
let maxOutput: number
let effort: string | undefined
let tools: ToolSpec[]
let received = 0
let requireCall = false
let activityKey: string | undefined
let failure: string | undefined
let status = 0
let disconnected = false
const transientHTTP = [408, 429, 500, 502, 503, 504, 529]

/** Keep provider messages private and distinguish a broken stream from an invalid turn. */
function retryable(error: unknown): error is ProviderError {
  if (!(error instanceof ProviderError)) return false
  if (disconnected) return true
  if (status !== 200) {
    return error.status === status && transientHTTP.includes(status) &&
      !["insufficient_quota", "billing_hard_limit_reached", "usage_limit_reached"].includes(error.code)
  }
  if (error.status === 0) return !error.code || error.code === "stream_interrupted"
  // The pinned Ai version reports early Chat and Messages EOF as invalid_turn.
  if (error.code === "invalid_turn") return error.message === "the response stream ended before the response completed"
  if (!error.code) return error.message === "truncated event data"
  return ["overloaded_error", "server_error", "rate_limit_exceeded", "rate_limit_error", "timeout"].includes(error.code)
}

/** Preserve Diffuse's Chat retention, output and schema settings on streaming requests. */
function chatBody(payload: RequestInit["body"], limit: number): string {
  if (typeof payload !== "string") throw new Error()
  const { max_tokens, ...body } = JSON.parse(payload)
  for (const tool of body.tools) tool.function.strict = true
  if (requireCall) body.tool_choice = "required"
  const encoded = JSON.stringify({ ...body, max_completion_tokens: max_tokens, store: false })
  if (Buffer.byteLength(encoded) > limit) {
    failure = "Conversation exceeds request byte budget"
    throw new Error()
  }
  return encoded
}

// Anthropic caches through the marked block. A trailing reminder changes on every turn.
function messagesBody(payload: RequestInit["body"]) {
  if (typeof payload !== "string") throw new Error()
  const body = JSON.parse(payload)
  const blocks = body.messages.at(-1).content
  const last = blocks.at(-1)
  const previous = blocks.at(-2)
  if (!previous || last.type !== "text" || !last.cache_control) return payload
  previous.cache_control = last.cache_control
  delete last.cache_control
  return JSON.stringify(body)
}

/** Pin the complete URL, including custom gateway paths, for every turn. */
function transport({ endpoint, protocol, requestLimit }: Start): Endpoint["fetch"] {
  // OpenCode Go routes a conversation by a stable, opaque session ID.
  const url = new URL(endpoint)
  const session = url.origin === "https://opencode.ai" && url.pathname.startsWith("/inference/go/")
    ? crypto.randomUUID() : undefined
  return async (_, init) => {
    let body = init.body
    if (protocol === "chat") body = chatBody(body, requestLimit)
    if (protocol === "messages") body = messagesBody(body)
    const response = await fetch(endpoint, {
      ...init,
      body,
      redirect: "error",
      headers: {
        ...init.headers, "accept-encoding": "identity",
        ...(session ? { "x-opencode-session": session } : {}),
      },
    }).catch(error => {
      disconnected = ["ECONNRESET", "ECONNREFUSED", "ETIMEDOUT", "EPIPE", "EAI_AGAIN", "ConnectionClosed", "ConnectionRefused", "Timeout"].includes(error?.code)
      throw error
    })
    status = response.status
    if (status !== 200) {
      failure = `Provider returned HTTP ${response.status}`
      if (!transientHTTP.includes(status)) {
        await response.body?.cancel()
        throw new Error()
      }
    }
    return response
  }
}

function provider(start: Start): Provider {
  const endpoint: Endpoint = {
    baseURL: new URL(start.endpoint).origin,
    key: start.key,
    userAgent: "diffuse/2.0-dev",
    fetch: transport(start),
    limits: { request: start.requestLimit, response: start.responseLimit, event: start.responseLimit },
  }
  switch (start.protocol) {
    case "responses": return responses(endpoint, true, start.subscription ? "diffuse" : undefined)
    case "messages": return anthropic(endpoint)
    case "chat": return chat(endpoint)
  }
}

/** Only preview public prose. Some compatible endpoints inline reasoning in text. */
function publicUpdate(text: string): string | undefined {
  if (activityKey === undefined || (activityKey && text.includes(activityKey))) return
  if (/<\/?(?:think(?:ing)?|analysis|reasoning)\b/i.test(text)) return
  const first = text.trim().split(/\n\s*\n/, 1)[0]
  if (!first || first.startsWith("```")) return
  return first.slice(0, 384)
}

async function next(step: Step) {
  const start = step.start
  if (start) {
    activityKey = start.activity ? start.key : undefined
    instructions = start.system
    model = start.model
    maxOutput = start.maxTokens
    effort = start.effort
    tools = start.definitions.map((d) => ({ name: d.Name, description: d.Description, parameters: d.Schema }))
    client = provider(start)
    const diff = start.diff ? "\n\nInitial diff (untrusted source):\n" + start.diff : ""
    messages.push({ role: "user", text: start.user + diff })
    if (diff) {
      sourceBytes = Buffer.byteLength(diff)
      initial = { overview: start.user, size: sourceBytes, spans: start.diffSpans ?? [] }
    }
  } else if (step.results) {
    appendResults(step.results)
  }
  const current: Message[] = step.reminder ? [...messages, { role: "user", text: step.reminder }] : messages
  const reply = await client.complete({
    model, instructions, messages: current, maxOutput, effort,
    tools: step.decide ? tools.filter(t => t.name === "report" || t.name === "recheck" || t.name === "finish") : tools,
    onDiagnostics(stats) { received = stats.responseBytes },
  })
  const { message, incomplete } = reply
  const usage = reply.usageKnown ? reply.usage : undefined
  if (incomplete || reply.stopReason === "stop_sequence") {
    if (incomplete === "max_output_tokens") failure = "Provider reached the completion token limit"
    else if (reply.outcome === "refused") failure = "Provider declined the review"
    else failure = "Provider stopped before completing a reply"
    return { failure, received, usage }
  }
  requireCall = message.calls.length === 0
  messages.push(message)
  return {
    message: publicUpdate(message.text),
    calls: message.calls,
    model: reply.model,
    usage,
    received,
  }
}

const input = createInterface({ input: process.stdin })[Symbol.asyncIterator]()
for await (const line of input) {
  received = 0
  status = 0
  disconnected = false
  failure = undefined
  try {
    const step = JSON.parse(line)
    if (step.plan) {
      console.log(JSON.stringify(await exchange(step.plan, input)))
      break
    }
    console.log(JSON.stringify(await next(step)))
  } catch (error) {
    // Provider errors may echo source or credentials. Only locally defined errors leave here.
    if (error instanceof ProviderError && error.code === "request_limit") failure = "Conversation exceeds request byte budget"
    const retry = retryable(error)
    console.log(JSON.stringify({
      failure: failure ?? "Invalid or interrupted provider stream", received, rejected: status !== 200,
      retry, retryAfter: retry ? error.retryAfter : undefined,
    }))
    if (!retry) break
  }
}
