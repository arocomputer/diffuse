// One Bun process per review. Go owns tool execution,
// cancellation, coverage and completion. Only completed turns cross stdout.
import { createInterface } from "node:readline"
import {
  anthropic, chat, ProviderError, responses,
  type Endpoint, type Message, type Provider, type ToolSpec,
} from "@arocomputer/ai"

type Start = {
  protocol: "chat" | "messages" | "responses"
  system: string
  user: string
  model: string
  key: string
  endpoint: string
  definitions: { Name: string; Description: string; Schema: object }[]
  effort?: string
  maxTokens: number
  requestLimit: number
  responseLimit: number
}
type Step = { start?: Start; results?: { id: string; output: string; source?: boolean }[]; reminder?: string }

const messages: Message[] = []
type Inspection = Extract<Message, { role: "tool" }>
const inspections: { item: Inspection; size: number }[] = []
let sourceBytes = 0
const historyBudget = 192 * 1024

/** Keep every call/result pair and the entire latest batch. Only older source
 * payloads may be replaced, after the provider has seen them at least once. */
function appendResults(results: NonNullable<Step["results"]>) {
  const previous = inspections.length
  for (const result of results) {
    const item: Inspection = { role: "tool", id: result.id, name: "", output: result.output }
    messages.push(item)
    if (result.source) {
      const size = new TextEncoder().encode(item.output).byteLength
      inspections.push({ item, size })
      sourceBytes += size
    }
  }
  for (let i = 0; i < previous && sourceBytes > historyBudget; i++) {
    const { item, size } = inspections.shift()!
    sourceBytes -= size
    item.output = "[Older source omitted from context. Repeat this call to inspect it again.]"
  }
}

let client: Provider
let instructions: string
let model: string
let maxOutput: number
let effort: string | undefined
let tools: ToolSpec[]
let received = 0
let requireCall = false
let failure = "Invalid or interrupted provider stream"

/** Preserve Diffuse's Chat retention, output and schema settings on streaming requests. */
function chatBody(payload: RequestInit["body"], limit: number): string {
  if (typeof payload !== "string") throw new Error()
  const { max_tokens, ...body } = JSON.parse(payload)
  for (const tool of body.tools) tool.function.strict = true
  if (requireCall) body.tool_choice = "required"
  const encoded = JSON.stringify({ ...body, max_completion_tokens: max_tokens, store: false })
  if (new TextEncoder().encode(encoded).byteLength > limit) {
    failure = "Conversation exceeds request byte budget"
    throw new Error()
  }
  return encoded
}

/** Pin the complete URL, including custom gateway paths, for every turn. */
function transport({ endpoint, protocol, requestLimit }: Start): Endpoint["fetch"] {
  // OpenCode Go routes a conversation by a stable, opaque session ID.
  const url = new URL(endpoint)
  const session = url.origin === "https://opencode.ai" && url.pathname.startsWith("/inference/go/")
    ? crypto.randomUUID() : undefined
  return async (_, init) => {
    const response = await fetch(endpoint, {
      ...init,
      body: protocol === "chat" ? chatBody(init.body, requestLimit) : init.body,
      redirect: "error",
      headers: {
        ...init.headers, "accept-encoding": "identity",
        ...(session ? { "x-opencode-session": session } : {}),
      },
    })
    if (response.status !== 200 || !response.body) {
      failure = `Provider returned HTTP ${response.status}`
      await response.body?.cancel()
      throw new Error()
    }
    return response
  }
}

/** Native transcript items stay with the client that produced them. */
function provider(start: Start): Provider {
  const endpoint: Endpoint = {
    baseURL: new URL(start.endpoint).origin,
    key: start.key,
    userAgent: "diffuse/2.0-dev",
    fetch: transport(start),
    limits: { request: start.requestLimit, response: start.responseLimit, event: start.responseLimit },
  }
  switch (start.protocol) {
    case "responses": return responses(endpoint, true)
    case "messages": return anthropic(endpoint)
    case "chat": return chat(endpoint)
  }
}

/** Return a complete batch for Go to validate before dispatch. */
async function next(step: Step) {
  const start = step.start
  if (start) {
    instructions = start.system
    model = start.model
    maxOutput = start.maxTokens
    effort = start.effort
    tools = start.definitions.map((d) => ({ name: d.Name, description: d.Description, parameters: d.Schema }))
    client = provider(start)
    messages.push({ role: "user", text: start.user })
  }
  appendResults(step.results ?? [])
  if (step.reminder) messages.push({ role: "user", text: step.reminder })
  const reply = await client.complete({
    model, instructions, tools, messages, maxOutput, effort,
    onDiagnostics(stats) { received = stats.responseBytes },
  })
  const { message, incomplete, usage } = reply
  if (incomplete || reply.stopReason === "stop_sequence") {
    if (incomplete === "max_output_tokens") failure = "Provider reached the completion token limit"
    else if (reply.outcome === "refused") failure = "Provider declined the review"
    else failure = "Provider stopped before completing a reply"
    throw new Error()
  }
  requireCall = message.calls.length === 0
  messages.push(message)
  return {
    calls: message.calls,
    model: reply.model,
    usage: reply.usageKnown ? { input: usage.input, output: usage.output } : undefined,
    received,
  }
}

for await (const line of createInterface({ input: process.stdin })) {
  received = 0
  try {
    console.log(JSON.stringify(await next(JSON.parse(line))))
  } catch (error) {
    // Provider errors may echo source or credentials. Only locally defined errors leave here.
    if (error instanceof ProviderError && error.code === "request_limit") failure = "Conversation exceeds request byte budget"
    console.log(JSON.stringify({ failure, received }))
    break
  }
}
