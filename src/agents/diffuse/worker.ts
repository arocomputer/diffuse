// One isolated Bun process per Responses conversation. Go owns tool execution,
// cancellation, coverage and completion. Only completed turns cross stdout.
import { createInterface } from "node:readline"
import { ProviderError, responses, type Endpoint, type Message, type Provider, type ToolSpec } from "@arocomputer/ai"

type Start = {
  system: string
  user: string
  model: string
  key: string
  endpoint: string
  definitions: { Name: string; Description: string; Schema: object }[]
  maxTokens: number
  requestLimit: number
  responseLimit: number
}
type Step = { start?: Start; results?: { id: string; output: string }[]; reminder?: string }

const messages: Message[] = []
let client: Provider
let instructions: string
let model: string
let maxOutput: number
let tools: ToolSpec[]
let received = 0
let failure = "Invalid or interrupted Responses stream"

/** Enforce the exact operator-selected endpoint and require HTTP 200. */
function transport(endpoint: string): Endpoint["fetch"] {
  return async (url, init) => {
    if (url !== endpoint) {
      failure = "Invalid provider URL"
      throw new Error()
    }
    const response = await fetch(url, {
      ...init,
      redirect: "error",
      headers: { ...init.headers, "accept-encoding": "identity" },
    })
    if (response.status !== 200 || !response.body) {
      failure = `Provider returned HTTP ${response.status}`
      await response.body?.cancel()
      throw new Error()
    }
    return response
  }
}

/** Keep native Responses items in this process and send only normalized calls back. */
async function next(step: Step) {
  const start = step.start
  if (start) {
    instructions = start.system
    model = start.model
    maxOutput = start.maxTokens
    tools = start.definitions.map((d) => ({ name: d.Name, description: d.Description, parameters: d.Schema }))
    client = responses({
      baseURL: start.endpoint.slice(0, -"/responses".length),
      key: start.key,
      userAgent: "diffuse",
      fetch: transport(start.endpoint),
      limits: { request: start.requestLimit, response: start.responseLimit, event: start.responseLimit },
    }, true)
    messages.push({ role: "user", text: start.user })
  }
  for (const result of step.results ?? []) {
    messages.push({ role: "tool", id: result.id, name: "", output: result.output })
  }
  if (step.reminder) messages.push({ role: "user", text: step.reminder })
  const reply = await client.complete({
    model, instructions, tools, messages, maxOutput,
    onDiagnostics(stats) { received = stats.responseBytes },
  })
  const { message, incomplete, usage } = reply
  if (incomplete) {
    failure = reply.outcome === "refused" ? "Provider declined the review" : "Provider stopped before completing a reply"
    throw new Error()
  }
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
