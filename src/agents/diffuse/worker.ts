// One isolated Bun process per Responses conversation. Go owns tool execution,
// cancellation, coverage and completion. Only completed turns cross stdout.
import { createInterface } from "node:readline"
import { responses, type Endpoint, type Message, type Provider, type ToolSpec } from "@arocomputer/ai"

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
let tools: ToolSpec[]
let received = 0
let failure = "Invalid or interrupted Responses stream"

/** Bound both the serialized conversation and the bytes read from the wire. */
function bounded(start: Start): Endpoint["fetch"] {
  return async (url, init) => {
    if (url !== start.endpoint || typeof init.body !== "string" || Buffer.byteLength(init.body) > start.requestLimit) {
      failure = "Invalid provider URL or conversation exceeds request byte budget"
      throw new Error()
    }
    const body = JSON.stringify({ ...JSON.parse(init.body), max_output_tokens: start.maxTokens })
    if (Buffer.byteLength(body) > start.requestLimit) {
      failure = "Conversation exceeds request byte budget"
      throw new Error()
    }
    const response = await fetch(url, { ...init, body, redirect: "error", headers: { ...init.headers, "accept-encoding": "identity" } })
    if (response.status !== 200 || !response.body) {
      failure = `Provider returned HTTP ${response.status}`
      await response.body?.cancel()
      throw new Error()
    }
    const stream = response.body.pipeThrough(new TransformStream({
      transform(chunk: Uint8Array, controller) {
        received += chunk.byteLength
        if (received > start.responseLimit) {
          failure = "Provider response exceeds byte budget"
          throw new Error()
        }
        controller.enqueue(chunk)
      },
    }))
    return new Response(stream)
  }
}

/** Keep native Responses items in this process and send only normalized calls back. */
async function next(step: Step) {
  const start = step.start
  if (start) {
    instructions = start.system
    model = start.model
    tools = start.definitions.map((d) => ({ name: d.Name, description: d.Description, parameters: d.Schema }))
    client = responses({
      baseURL: start.endpoint.slice(0, -"/responses".length),
      key: start.key,
      userAgent: "diffuse",
      fetch: bounded(start),
    }, true)
    messages.push({ role: "user", text: start.user })
  }
  for (const result of step.results ?? []) {
    messages.push({ role: "tool", id: result.id, name: "", output: result.output })
  }
  if (step.reminder) messages.push({ role: "user", text: step.reminder })
  const { message, usage, incomplete } = await client.complete({ model, instructions, tools, messages })
  if (incomplete) {
    failure = "Provider stopped before completing a reply"
    throw new Error()
  }
  messages.push(message)
  // A missing provider usage record is normalized to zeros by the client.
  return { calls: message.calls, usage: usage.input === 0 ? undefined : usage, received }
}

for await (const line of createInterface({ input: process.stdin })) {
  received = 0
  try {
    console.log(JSON.stringify(await next(JSON.parse(line))))
  } catch {
    // Provider errors may echo source or credentials. Only locally defined errors leave here.
    console.log(JSON.stringify({ failure, received }))
    break
  }
}
