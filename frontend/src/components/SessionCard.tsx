import { useState, type ReactNode } from 'react'
import type { Run, RunEvent } from '../lib/api'
import { buildSessionRows, type SessionRow } from '../lib/session'
import { renderMarkdown } from '../lib/markdown'
import { durationOf, shortId, timeOf } from '../lib/format'
import { Card } from './library/Card'

/* ---- card styling ----
 * The trace layout is styled with utilities: the timestamp gutter narrows on phones
 * and the row content below it is a shrinkable, truncating column, so a long tool
 * name, argument or result never pushes the page sideways. The message, markdown and
 * tool-chip *content* classes are the shared ones the chat drawer also uses, so the
 * trace and the drawer render the same transcript identically.
 */

const headTitleCls = 'shrink-0 font-display text-[15px] font-medium text-bright'

const headCountCls = 'min-w-0 break-words font-mono text-[9.5px] uppercase tracking-[0.12em] text-dim sm:ml-auto'

const flowCls = 'flex min-w-0 flex-col gap-3.5'

/** One trace row: [timestamp gutter | content]. Below sm the gutter is narrower. */
const rowCls =
  '-mx-3.5 flex min-w-0 gap-3 px-3.5 py-1 transition-colors duration-150 hover:bg-[rgba(195,204,210,0.055)]'

const timeCls = 'w-[46px] shrink-0 pt-[3px] text-right font-mono text-[9.5px] tabular-nums text-dim sm:w-[52px]'

const rowBodyCls = 'min-w-0 flex-1'

const finalCls = 'flex min-w-0 flex-col'

const finalKickerCls = 'mb-[9px] font-mono text-[9.5px] font-bold uppercase tracking-[0.15em] text-dim'

const toolNameCls =
  'max-w-[45%] shrink-0 truncate font-mono text-[10px] font-bold uppercase tracking-[0.08em] text-accent'

const toolSummaryCls = 'min-w-0 flex-1 truncate text-dim'

const sysRowCls = 'flex min-w-0 items-baseline gap-2 text-[11.5px] leading-[1.6] text-dim'

const sysKindCls = 'shrink-0 font-mono text-[9px] font-bold uppercase tracking-[0.12em]'

const sysDetailCls = 'min-w-0 break-words'

const pendingCls = 'mt-2 font-mono text-[9.5px] uppercase tracking-[0.1em] text-dim'

const footCountCls = 'min-w-0 break-words'

const footActionsCls = 'ml-auto flex shrink-0 flex-wrap items-center justify-end gap-2'

const miniBtnCls =
  'shrink-0 cursor-pointer rounded-md border border-line-2 bg-transparent px-3 py-[5px] font-mono text-[10.5px] font-bold uppercase tracking-[0.1em] text-text transition-colors duration-150 hover:border-[rgba(232,192,122,0.45)] hover:bg-[rgba(232,192,122,0.06)] hover:text-warm'

function isActive(run: Run): boolean {
  return run.status === 'pending' || run.status === 'running'
}

function ToolMarker({ state }: { state: 'pending' | 'error' | 'ok' }) {
  // The spinner is the only non-utility visual on a marker: it needs a keyframes
  // rule, which lives in the theme block as the --animate-marker token.
  if (state === 'pending') {
    return (
      <span
        className="flex size-3 shrink-0 animate-marker items-center justify-center rounded-full border-[1.6px] border-accent border-t-transparent"
        role="img"
        aria-label="running"
      />
    )
  }
  if (state === 'error') {
    return (
      <span className="flex size-3 shrink-0 items-center justify-center text-err" role="img" aria-label="failed">
        <svg viewBox="0 0 12 12" width="11" height="11" aria-hidden="true">
          <path d="M3 3L9 9M9 3L3 9" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" fill="none" />
        </svg>
      </span>
    )
  }
  return (
    <span className="flex size-3 shrink-0 items-center justify-center text-accent-2" role="img" aria-label="succeeded">
      <svg viewBox="0 0 12 12" width="11" height="11" aria-hidden="true">
        <path d="M2.5 6.5L5 9L9.5 3.5" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" fill="none" />
      </svg>
    </span>
  )
}

/** A non-model row (settled / missed / error) — a kind label plus its detail. */
function SystemRow({ label, tone, detail }: { label: string; tone: 'accent' | 'err' | 'warm'; detail: string }) {
  const toneCls = tone === 'accent' ? 'text-accent' : tone === 'err' ? 'text-err' : 'text-warm'
  return (
    <div className={sysRowCls}>
      <span className={`${sysKindCls} ${toneCls}`}>{label}</span>
      <span className={sysDetailCls}>{detail}</span>
    </div>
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
        inner = <div className="chat-md min-w-0" dangerouslySetInnerHTML={{ __html: renderMarkdown(row.full) }} />
        break
      case 'tool': {
        const open = expandedAll || openRows.has(row.seq)
        const preview = row.args ? row.args.replace(/\s+/g, ' ').slice(0, 160) : ''
        inner = (
          <div className="chat-tool-row min-w-0">
            <button
              type="button"
              className="chat-tool-oneliner min-w-0"
              onClick={() => toggle(row.seq)}
              title={open ? 'Click to collapse' : 'Click to expand args and result'}
            >
              <ToolMarker state={row.result === null ? 'pending' : row.isError ? 'error' : 'ok'} />
              <span className={toolNameCls}>{row.name}</span>
              <span className={toolSummaryCls}>{preview}</span>
            </button>
            {open && (
              <div className="chat-tool-detail min-w-0">
                {row.args ? <pre className="chat-tool-detail-json">{row.args}</pre> : null}
                {row.result !== null ? (
                  <pre className="chat-tool-detail-json">{row.result}</pre>
                ) : (
                  <div className={pendingCls}>waiting for result…</div>
                )}
              </div>
            )}
          </div>
        )
        break
      }
      case 'complete':
        inner = <SystemRow label="settled" tone="accent" detail={row.detail} />
        break
      case 'missed':
        inner = <SystemRow label="missed" tone="warm" detail={row.detail} />
        break
      case 'error':
        inner = <SystemRow label="error" tone="err" detail={row.detail} />
        break
    }
    return (
      <div className={rowCls} key={`${row.kind}-${row.seq}`}>
        <span className={timeCls}>{timeOf(row.createdAt) || row.seq}</span>
        <div className={rowBodyCls}>{inner}</div>
      </div>
    )
  }

  const head = (
    <>
      <span className={headTitleCls}>Session</span>
      <span className={headCountCls}>
        {events?.length ?? 0} events · {shortId(run.id)}
      </span>
    </>
  )

  const foot = (
    <>
      <span className={footCountCls}>
        {events?.length ?? 0} events · {textCount} text · {toolCount} tool
      </span>
      <div className={footActionsCls}>
        {!active && hasFinal && (
          <button type="button" className={miniBtnCls} onClick={() => setShowFull((v) => !v)}>
            {showFull ? 'Hide full session' : 'Show full session'}
          </button>
        )}
        {!showFinal && toolCount > 0 && (
          <button type="button" className={miniBtnCls} onClick={() => setExpandedAll((v) => !v)}>
            {expandedAll ? 'Collapse all' : 'Expand all'}
          </button>
        )}
      </div>
    </>
  )

  return (
    <Card className="min-w-0" head={head} foot={foot}>
      {showFinal ? (
        <div className={finalCls}>
          <div className={finalKickerCls}>{hasError ? 'Error' : 'Final message'}</div>
          {hasError ? (
            <div className="chat-error min-w-0">{run.error}</div>
          ) : (
            <div className="chat-md min-w-0" dangerouslySetInnerHTML={{ __html: renderMarkdown(finalText) }} />
          )}
        </div>
      ) : (
        <div className={flowCls}>
          <div className={rowCls}>
            <span className={timeCls}>{timeOf(run.started_at)}</span>
            <div className={rowBodyCls}>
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
