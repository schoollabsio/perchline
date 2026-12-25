import { useState, type ReactNode } from 'react'
import type { Run, RunEvent } from '../lib/api'
import { buildSessionRows, type SessionRow } from '../lib/session'
import { renderMarkdown } from '../lib/markdown'
import { durationOf, shortId, timeOf } from '../lib/format'
import { Card } from './library/Card'

function isActive(run: Run): boolean {
  return run.status === 'pending' || run.status === 'running'
}

function ToolMarker({ state }: { state: 'pending' | 'error' | 'ok' }) {
  if (state === 'pending') {
    return <span className="session-marker session-marker-pending" role="img" aria-label="running" />
  }
  if (state === 'error') {
    return (
      <span className="session-marker session-marker-error" role="img" aria-label="failed">
        <svg viewBox="0 0 12 12" width="11" height="11" aria-hidden="true">
          <path d="M3 3L9 9M9 3L3 9" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" fill="none" />
        </svg>
      </span>
    )
  }
  return (
    <span className="session-marker session-marker-ok" role="img" aria-label="succeeded">
      <svg viewBox="0 0 12 12" width="11" height="11" aria-hidden="true">
        <path d="M2.5 6.5L5 9L9.5 3.5" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" fill="none" />
      </svg>
    </span>
  )
}

/**
 * Run session — the run's transcript rendered as a document (GPT/Gemini style),
 * not a timeline. The prompt is the top user message; assistant turns render as
 * full markdown; tool calls and system events are clearly denoted non-model rows.
 * Every row carries its timestamp in a left gutter.
 *
 * A completed run shows the operator's final assistant message (run.output) with a
 * "Show full session" toggle that expands the whole chat. Active runs stream the
 * chat directly.
 */
export function SessionCard({ run, events }: { run: Run; events: RunEvent[] | null }) {
  const [showFull, setShowFull] = useState(false)
  const [openRows, setOpenRows] = useState<Set<number>>(new Set())
  const [expandedAll, setExpandedAll] = useState(false)

  const rows = buildSessionRows(events ?? [], {
    durationLabel: durationOf(run.duration_ms),
    statusLabel: run.status,
  })
  const textCount = rows.filter((r) => r.kind === 'text').length
  const toolCount = rows.filter((r) => r.kind === 'tool').length

  const active = isActive(run)
  const finalText = (run.output ?? '').trim()
  const hasError = !!run.error && run.error.trim().length > 0
  const hasFinal = finalText.length > 0 || hasError
  const showFinal = !active && hasFinal && !showFull

  const toggle = (seq: number) => {
    setOpenRows((prev) => {
      const next = new Set(prev)
      if (next.has(seq)) next.delete(seq)
      else next.add(seq)
      return next
    })
  }

  const renderRow = (row: SessionRow) => {
    let inner: ReactNode = null
    switch (row.kind) {
      case 'text':
        inner = <div className="chat-md" dangerouslySetInnerHTML={{ __html: renderMarkdown(row.full) }} />
        break
      case 'tool': {
        const open = expandedAll || openRows.has(row.seq)
        const preview = row.args ? row.args.replace(/\s+/g, ' ').slice(0, 160) : ''
        inner = (
          <div className="chat-tool-row">
            <button
              type="button"
              className="chat-tool-oneliner"
              onClick={() => toggle(row.seq)}
              title={open ? 'Click to collapse' : 'Click to expand args and result'}
            >
              <ToolMarker state={row.result === null ? 'pending' : row.isError ? 'error' : 'ok'} />
              <span className="session-tool-name">{row.name}</span>
              <span className="session-tool-summary">{preview}</span>
            </button>
            {open && (
              <div className="chat-tool-detail">
                {row.args ? <pre className="chat-tool-detail-json">{row.args}</pre> : null}
                {row.result !== null ? (
                  <pre className="chat-tool-detail-json">{row.result}</pre>
                ) : (
                  <div className="s-pending">waiting for result…</div>
                )}
              </div>
            )}
          </div>
        )
        break
      }
      case 'complete':
        inner = (
          <div className="session-sys session-sys-settled">
            <span className="session-sys-kind">settled</span>
            <span className="session-sys-detail">{row.detail}</span>
          </div>
        )
        break
      case 'missed':
        inner = (
          <div className="session-sys session-sys-missed">
            <span className="session-sys-kind">missed</span>
            <span className="session-sys-detail">{row.detail}</span>
          </div>
        )
        break
      case 'error':
        inner = (
          <div className="session-sys session-sys-error">
            <span className="session-sys-kind">error</span>
            <span className="session-sys-detail">{row.detail}</span>
          </div>
        )
        break
    }
    return (
      <div className="session-row" key={`${row.kind}-${row.seq}`}>
        <span className="session-time">{timeOf(row.createdAt) || row.seq}</span>
        <div className="session-row-body">{inner}</div>
      </div>
    )
  }

  const head = (
    <>
      <span>Session</span>
      <span className="ph-right">
        {events?.length ?? 0} events · {shortId(run.id)}
      </span>
    </>
  )

  const foot = (
    <>
      <span>
        {events?.length ?? 0} events · {textCount} text · {toolCount} tool
      </span>
      <div className="session-foot-actions">
        {!active && hasFinal && (
          <button type="button" className="btn-ghost-mini" onClick={() => setShowFull((v) => !v)}>
            {showFull ? 'Hide full session' : 'Show full session'}
          </button>
        )}
        {!showFinal && toolCount > 0 && (
          <button type="button" className="btn-ghost-mini" onClick={() => setExpandedAll((v) => !v)}>
            {expandedAll ? 'Collapse all' : 'Expand all'}
          </button>
        )}
      </div>
    </>
  )

  return (
    <Card className="session-card" head={head} foot={foot}>
      {showFinal ? (
        <div className="session-final">
          <div className="ph-mini">{hasError ? 'Error' : 'Final message'}</div>
          {hasError ? (
            <div className="chat-error">{run.error}</div>
          ) : (
            <div className="chat-md" dangerouslySetInnerHTML={{ __html: renderMarkdown(finalText) }} />
          )}
        </div>
      ) : (
        <div className="session-flow">
          <div className="session-row" key="user-prompt">
            <span className="session-time">{timeOf(run.started_at)}</span>
            <div className="session-row-body">
              <div className="chat-msg user">
                <div className="chat-msg-body">{(run.input ?? '').trim() || '(operator prompt)'}</div>
              </div>
            </div>
          </div>
          {events === null && <div className="empty">loading events…</div>}
          {events?.length === 0 && <div className="empty">no events recorded</div>}
          {rows.map(renderRow)}
        </div>
      )}
    </Card>
  )
}
