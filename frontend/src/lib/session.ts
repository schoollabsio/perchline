// Render stored pi events into a readable session-trace structure.
//
// Event data is the raw pi event JSON (see perchline/executor.go):
//   text          -> message_update {assistantMessageEvent: {type: text_delta, delta, contentIndex}}
//   tool_call     -> message_update {assistantMessageEvent: {type: toolcall_end, toolCall: {id, name, arguments}}}
//   tool_result   -> tool_execution_end {toolName, result: {content: [{text}]}, isError}
//   complete      -> agent_settled
//   missed        -> {reason: "queue_full"}
import type { RunEvent } from './api'
import { truncate } from './format'

export type SessionRow =
  | { kind: 'text'; seq: number; createdAt: string | null; full: string }
  | { kind: 'tool'; seq: number; createdAt: string | null; name: string; args: string; result: string | null; isError: boolean }
  | { kind: 'complete'; seq: number; createdAt: string | null; detail: string }
  | { kind: 'missed'; seq: number; createdAt: string | null; detail: string }
  | { kind: 'error'; seq: number; createdAt: string | null; detail: string }

export interface SessionContext {
  durationLabel?: string
  statusLabel?: string
}

function parseJson(data: string | null | undefined): any {
  if (!data) return null
  try {
    return JSON.parse(data)
  } catch {
    return null
  }
}

/**
 * Group the raw stream into display rows: one row per assistant text block
 * (full text, untruncated), one row per tool call (args + its result),
 * and one small row per complete/missed/error event.
 */
export function buildSessionRows(events: RunEvent[], ctx: SessionContext = {}): SessionRow[] {
  const rows: SessionRow[] = []
  let active = false
  let buf = ''
  let bufSeq = 0
  let bufCreatedAt: string | null = null
  let bufIndex: unknown = undefined
  let lastTool: Extract<SessionRow, { kind: 'tool' }> | null = null

  const flush = () => {
    const t = buf.trim()
    if (t) rows.push({ kind: 'text', seq: bufSeq, createdAt: bufCreatedAt, full: t })
    buf = ''
    active = false
    bufIndex = undefined
  }

  for (const e of events) {
    if (e.type === 'text') {
      if (!active) {
        active = true
        bufSeq = e.seq
        bufCreatedAt = e.created_at ?? null
      }
      const raw = parseJson(e.data)
      const mu = raw?.assistantMessageEvent
      const delta = typeof mu?.delta === 'string' ? mu.delta : ''
      const idx = mu?.contentIndex
      const bothIndexed = typeof idx === 'number' && typeof bufIndex === 'number'
      if (bothIndexed && idx !== bufIndex) {
        flush()
        active = true
        bufSeq = e.seq
        bufCreatedAt = e.created_at ?? null
      }
      if (typeof idx === 'number') bufIndex = idx
      buf += delta
      continue
    }
    flush()
    if (e.type === 'tool_call') {
      const raw = parseJson(e.data)
      const tc = raw?.toolCall ?? raw?.assistantMessageEvent?.toolCall
      const name = typeof tc?.name === 'string' && tc.name ? tc.name : 'tool'
      let args = ''
      if (tc?.arguments !== undefined && tc?.arguments !== null) {
        try {
          args = JSON.stringify(tc.arguments, null, 2)
        } catch {
          args = String(tc.arguments)
        }
      } else if (typeof raw?.assistantMessageEvent?.delta === 'string') {
        // legacy partial record (first delta only)
        args = raw.assistantMessageEvent.delta
      } else {
        args = e.data ?? ''
      }
      const row: SessionRow = { kind: 'tool', seq: e.seq, createdAt: e.created_at ?? null, name, args, result: null, isError: false }
      rows.push(row)
      lastTool = row as Extract<SessionRow, { kind: 'tool' }>
      continue
    }
    if (e.type === 'tool_result') {
      const raw = parseJson(e.data)
      const name = typeof raw?.toolName === 'string' ? raw.toolName : ''
      const text = raw?.result?.content?.[0]?.text ?? ''
      const isErr = raw?.isError === true
      if (lastTool && lastTool.result === null) {
        lastTool.result = text
        lastTool.isError = isErr
        if (name && lastTool.name === 'tool') lastTool.name = name
      } else {
        rows.push({ kind: 'tool', seq: e.seq, createdAt: e.created_at ?? null, name: name || 'tool', args: '', result: text, isError: isErr })
      }
      lastTool = null
      continue
    }
    lastTool = null
    if (e.type === 'complete') {
      const head = ctx.statusLabel ? ctx.statusLabel.toUpperCase() : 'DONE'
      const detail = ctx.durationLabel ? `${head} · ${ctx.durationLabel}` : head
      rows.push({ kind: 'complete', seq: e.seq, createdAt: e.created_at ?? null, detail })
    } else if (e.type === 'missed') {
      const raw = parseJson(e.data)
      rows.push({ kind: 'missed', seq: e.seq, createdAt: e.created_at ?? null, detail: truncate(String(raw?.reason ?? 'missed')) })
    } else {
      rows.push({ kind: 'error', seq: e.seq, createdAt: e.created_at ?? null, detail: e.data ?? '' })
    }
  }
  flush()
  return rows
}

/** The prompt that started the run — rendered as the trace's first row. */
export function promptRow(input: string | undefined, trigger: string): { detail: string; triggerLabel: string } {
  const prompt = (input ?? '').trim()
  const triggerLabel = trigger === 'delegate' ? 'operator → operator' : trigger
  const detail = prompt ? `${triggerLabel} · "${prompt}"` : `${triggerLabel} · (operator prompt)`
  return { detail, triggerLabel }
}
