import type { RenderedEvent } from '../lib/events'
import { StatusDot } from './StatusDot'
import type { DotKind } from './StatusDot'

const TONE_CLASS: Record<RenderedEvent['tone'], string> = {
  text: 'ev-text',
  tool: 'ev-tool',
  complete: 'ev-complete',
  error: 'ev-error',
  missed: 'ev-missed',
  prompt: 'ev-prompt',
}

const DOT_CLASS: Record<DotKind, DotKind> = {
  run: 'run',
  ok: 'ok',
  err: 'err',
  idle: 'idle',
  off: 'off',
}

// One trace row: dot · seq · type pill · detail.
export function EventRow({ seq, event }: { seq: number; event: RenderedEvent }) {
  return (
    <div className={`event-row ${TONE_CLASS[event.tone]}`}>
      <StatusDot kind={DOT_CLASS[event.dot]} />
      <span className="t">#{String(seq).padStart(2, '0')}</span>
      <span className="type">{event.label}</span>
      <span className="detail" title={event.detail}>
        {event.detail}
      </span>
    </div>
  )
}
