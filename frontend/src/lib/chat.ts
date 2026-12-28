// Typed client for Perchline's AI chat panel (/v2/chat).
//
// The requests themselves are not re-implemented here: every call goes through
// the shared request core in ./api, which owns the headers, the JSON
// serialization and the "non-OK response → ApiError" translation. This file only
// owns what is specific to the chat panel: the SSE event stream and the shape of
// a chat history.

import { request } from './api'

export interface ChatToolCall {
  id: string
  name: string
  arguments: any
}

export interface ChatToolResult {
  call_id: string
  description: string
  result: any
}

export interface ChatMessage {
  role: 'user' | 'assistant'
  content: string
  tool_calls?: ChatToolCall[]
  tool_results?: ChatToolResult[]
  created_at: string
}

export interface ChatHistory {
  messages: ChatMessage[]
  summary?: string
  provider?: string
  model?: string
  proposals?: Proposal[]
}

/**
 * A history always carries both collections, so a server that omits them answers
 * with empty ones rather than a shape the panel has to re-check.
 */
function normalizeHistory(h: ChatHistory): ChatHistory {
  return { ...h, messages: h.messages ?? [], proposals: h.proposals ?? [] }
}

/** The history endpoints answer with a JSON `ChatHistory`. */
async function history(res: Response): Promise<ChatHistory> {
  return normalizeHistory((await res.json()) as ChatHistory)
}

export async function loadChat(): Promise<ChatHistory> {
  return request<ChatHistory>('/v2/chat', {}, history)
}

export async function resetChat(): Promise<ChatHistory> {
  return request<ChatHistory>('/v2/chat/reset', { method: 'POST' }, history)
}

export type ChatEvent =
  | { type: 'start'; provider: string; model: string }
  | { type: 'tool'; id: string; name: string; description: string; result?: any }
  | { type: 'message'; content: string; tool_calls: number; tool_results: number }
  | { type: 'done'; provider: string; model: string }
  | { type: 'error'; message: string }
  | { type: 'proposal'; proposal: Proposal }
  | { type: 'compacted'; summary: string }

async function parseSSE(res: Response, onEvent: (ev: ChatEvent) => void) {
  const reader = res.body?.getReader()
  if (!reader) return
  const decoder = new TextDecoder()
  let buf = ''
  for (;;) {
    const { done, value } = await reader.read()
    if (done) break
    buf += decoder.decode(value, { stream: true })
    const parts = buf.split('\n\n')
    buf = parts.pop() ?? ''
    for (const part of parts) {
      let event = ''
      let data = ''
      for (const line of part.split('\n')) {
        if (line.startsWith('event: ')) event = line.slice(7)
        else if (line.startsWith('data: ')) data += line.slice(6)
      }
      if (!event || !data) continue
      let parsed: any = null
      try { parsed = JSON.parse(data) } catch { continue }
      if (event === 'start') onEvent({ type: 'start', provider: parsed.provider, model: parsed.model })
      else if (event === 'tool') onEvent({ type: 'tool', id: parsed.id, name: parsed.name, description: parsed.description, result: parsed.result })
      else if (event === 'message') onEvent({ type: 'message', content: parsed.content, tool_calls: parsed.tool_calls, tool_results: parsed.tool_results })
      else if (event === 'done') onEvent({ type: 'done', provider: parsed.provider, model: parsed.model })
      else if (event === 'error') onEvent({ type: 'error', message: parsed.message })
      else if (event === 'proposal') onEvent({ type: 'proposal', proposal: parsed as Proposal })
      else if (event === 'compacted') onEvent({ type: 'compacted', summary: parsed.summary })
    }
  }
}

export async function sendChat(opts: {
  provider: string
  model: string
  content: string
  page: any
  signal?: AbortSignal
  onEvent: (ev: ChatEvent) => void
}): Promise<void> {
  await request(
    '/v2/chat/message',
    {
      method: 'POST',
      accept: 'text/event-stream',
      body: {
        provider: opts.provider,
        model: opts.model,
        content: opts.content,
        page: opts.page,
      },
      signal: opts.signal,
    },
    async (res) => {
      await parseSSE(res, opts.onEvent)
    },
  )
}

export interface Proposal {
  id: string
  kind: 'operator_create' | 'operator_update' | 'operator_delete' | 'provider_create' | 'provider_update' | 'provider_delete'
  target: string
  description: string
  body: any
  created_at: string
  status: 'pending' | 'applied' | 'rejected' | 'failed'
  error?: string
}

type ApprovalResult = { proposal: Proposal; result?: any; error?: string }

export async function approveProposal(proposalId: string, action: 'apply' | 'reject'): Promise<ApprovalResult> {
  return request<ApprovalResult>(
    '/v2/chat/approve',
    { method: 'POST', body: { proposal_id: proposalId, action } },
    async (res) => (await res.json()) as ApprovalResult,
  )
}
