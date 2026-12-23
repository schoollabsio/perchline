// Render stored pi events into inspectable rows.
//
// Event data is the raw pi event JSON (see perchline/executor.go):
//   text / tool_call  -> message_update  {assistantMessageEvent: {type: text_delta|toolcall_delta, delta}}
//   tool_result       -> tool_execution_end {toolName, result: {content: [{text}]}, isError}
//   complete          -> agent_settled
//   missed            -> {reason: "queue_full"}
import type { RunEvent } from './api'
import { truncate } from './format'

export interface RenderedEvent {
  tone: 'text' | 'tool' | 'complete' | 'error' | 'missed' | 'prompt'
  dot: 'run' | 'ok' | 'err' | 'idle' | 'off'
  label: string
  detail: string
}

function parseJson(data: string | null | undefined): any {
  if (!data) return null
  try {
    return JSON.parse(data)
  } catch {
    return null
  }
}

export interface TracedRow {
  seq: number
  event: RenderedEvent
}

export interface RenderContext {
  durationLabel?: string
  statusLabel?: string
}

/**
 * Group the raw stream into one row per assistant text block instead of one
 * row per streamed chunk — the trace shows messages, not deltas. Non-text
 * events (tool calls, results, complete, missed, error) keep their own rows,
 * in order. Grouped rows show the first event's seq; the full text stays in
 * the tooltip.
 */
export function groupRunEvents(events: RunEvent[], ctx: RenderContext = {}): TracedRow[] {
  const rows: TracedRow[] = []
  let buf: string | null = null // concatenated delta text for the current block
  let bufSeq = 0
  let bufIndex: unknown = undefined

  const flush = () => {
    if (buf === null) return
    const text = buf.trim()
    rows.push({
      seq: bufSeq,
      event: {
        tone: 'text',
        dot: 'run',
        label: 'text',
        // one-line row: collapse whitespace for display; the tooltip keeps the raw text
        detail: text ? truncate(text.replace(/\s+/g, ' ')) : '(text)',
      },
    })
    buf = null
    bufSeq = 0
    bufIndex = undefined
  }

  for (const e of events) {
    if (e.type !== 'text') {
      flush()
      rows.push({ seq: e.seq, event: renderEvent(e, ctx.durationLabel, ctx.statusLabel) })
      continue
    }
    const raw = parseJson(e.data)
    const mu = raw?.assistantMessageEvent
    const delta = typeof mu?.delta === 'string' ? mu.delta : ''
    const contentIndex = mu?.contentIndex
    const bothIndexed = typeof contentIndex === 'number' && typeof bufIndex === 'number'
    if (bothIndexed && contentIndex !== bufIndex) {
      flush() // a different content block starts a new row
    }
    if (buf === null) {
      buf = ''
      bufSeq = e.seq
      bufIndex = contentIndex
    }
    buf += delta
  }
  flush()
  return rows
}

// The prompt that started the run — rendered as the trace's first row.
// Keeps the trace self-describing: the ask is shown before the events.
export function renderPrompt(input: string | undefined, trigger: string): RenderedEvent {
  const prompt = (input ?? '').trim()
  const triggerLabel = trigger === 'delegate' ? 'operator → operator' : trigger
  const detail = prompt ? `${triggerLabel} · "${truncate(prompt)}"` : `${triggerLabel} · (operator prompt)`
  return { tone: 'prompt', dot: 'idle', label: 'prompt', detail }
}

export function renderEvent(e: RunEvent, durationLabel?: string, statusLabel?: string): RenderedEvent {
  const raw = parseJson(e.data)
  switch (e.type) {
    case 'text': {
      const delta = raw?.assistantMessageEvent?.delta ?? ''
      return { tone: 'text', dot: 'run', label: 'text', detail: truncate(delta) || '(text delta)' }
    }
    case 'tool_call': {
      const delta = raw?.assistantMessageEvent?.delta ?? ''
      return { tone: 'tool', dot: 'run', label: 'tool_call', detail: truncate(delta) || '(tool call)' }
    }
    case 'tool_result': {
      const name = raw?.toolName ?? 'tool'
      const text = raw?.result?.content?.[0]?.text ?? ''
      const isErr = raw?.isError === true
      const detail = text ? `${name} · ${text}` : String(name)
      return { tone: 'tool', dot: isErr ? 'err' : 'ok', label: 'tool_result', detail: truncate(detail) || '(tool result)' }
    }
    case 'complete': {
      const head = statusLabel ? statusLabel.toUpperCase() : 'DONE'
      const detail = durationLabel ? `${head} · ${durationLabel}` : head
      return { tone: 'complete', dot: 'ok', label: 'complete', detail }
    }
    case 'missed': {
      const reason = raw?.reason ?? 'missed'
      return { tone: 'missed', dot: 'off', label: 'missed', detail: truncate(String(reason)) }
    }
    default: {
      // unknown / error: show the raw data rather than inventing a detail
      return { tone: 'error', dot: 'err', label: e.type || 'error', detail: truncate(e.data ?? '') }
    }
  }
}
