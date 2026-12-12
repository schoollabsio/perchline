import { useState } from 'react'
import type { Run, RunEvent } from '../lib/api'
import { buildSessionRows, promptRow, type SessionRow } from '../lib/session'
import { Badge, statusToBadge } from './Badge'
import { StatusDot, statusToDot } from './StatusDot'
import { TriggerPill } from './TriggerPill'
import { costOf, durationOf, timeOf } from '../lib/format'

// One display row in the session trace: dot · seq · role/tag · content.
function RowDot({ kind }: { kind: 'run' | 'ok' | 'err' | 'idle' | 'off' }) {
  return <StatusDot kind={kind} />
}

export function SessionTrace({ run, events }: { run: Run; events: RunEvent[] | null }) {
  const [expandedAll, setExpandedAll] = useState(false)
  const [openRows, setOpenRows] = useState<Set<number>>(new Set())

  const badge = statusToBadge(run.status)
  const rows = buildSessionRows(events ?? [], {
    durationLabel: durationOf(run.duration_ms),
    statusLabel: run.status,
  })
  const prompt = promptRow(run.input, run.trigger)
  const textCount = rows.filter((r) => r.kind === 'text').length
  const toolCount = rows.filter((r) => r.kind === 'tool').length
  const eventCount = events?.length ?? 0

  const toggle = (seq: number) => {
    setOpenRows((prev) => {
      const next = new Set(prev)
      if (next.has(seq)) next.delete(seq)
      else next.add(seq)
      return next
    })
  }

  const renderRow = (row: SessionRow) => {
    switch (row.kind) {
      case 'text':
        return (
          <div className="s-row s-text" key={`t-${row.seq}`}>
            <span className="s-seq">#{String(row.seq).padStart(2, '0')}</span>
            <RowDot kind="run" />
            <div className="s-body">
              <div className="s-role">message · assistant</div>
              <div className="s-msg">{row.full}</div>
            </div>
          </div>
        )
      case 'tool': {
        const open = expandedAll || openRows.has(row.seq)
        const summary = [row.name, row.args ? row.args.replace(/\s+/g, ' ') : ''].filter(Boolean).join(' · ')
        return (
          <div className="s-row s-tool" key={`tool-${row.seq}`}>
            <span className="s-seq">#{String(row.seq).padStart(2, '0')}</span>
            <RowDot kind={row.isError ? 'err' : row.result === null ? 'run' : 'ok'} />
            <div className="s-body">
              <div
                className="s-toolrow"
                title={open ? 'Click to collapse' : 'Click to expand args and result'}
                onClick={() => toggle(row.seq)}
              >
                <span className="s-toolname">{row.name}</span>
                <span className="s-toolsum">{summary}</span>
                {row.result === null ? (
                  <span className="s-pill s-pill-run">pending</span>
                ) : row.isError ? (
                  <span className="s-pill s-pill-err">error</span>
                ) : (
                  <span className="s-pill s-pill-ok">ok</span>
                )}
                <span className="s-chev">{open ? '▴' : '▾'}</span>
              </div>
              {open && (
                <>
                  {row.args ? (
                    <pre className="s-pre">{row.args}</pre>
                  ) : null}
                  {row.result !== null ? (
                    <pre className="s-pre">{row.result}</pre>
                  ) : (
                    <div className="s-pending">waiting for result…</div>
                  )}
                </>
              )}
            </div>
          </div>
        )
      }
      case 'complete':
        return (
          <div className="s-row s-complete" key={`c-${row.seq}`}>
            <span className="s-seq">#{String(row.seq).padStart(2, '0')}</span>
            <RowDot kind="ok" />
            <div className="s-body">
              <div className="s-role">complete</div>
              <div className="s-msg s-msg-dim">{row.detail}</div>
            </div>
          </div>
        )
      case 'missed':
        return (
          <div className="s-row s-missed" key={`m-${row.seq}`}>
            <span className="s-seq">#{String(row.seq).padStart(2, '0')}</span>
            <RowDot kind="off" />
            <div className="s-body">
              <div className="s-role">missed</div>
              <div className="s-msg s-msg-dim">{row.detail}</div>
            </div>
          </div>
        )
      case 'error':
        return (
          <div className="s-row s-error" key={`e-${row.seq}`}>
            <span className="s-seq">#{String(row.seq).padStart(2, '0')}</span>
            <RowDot kind="err" />
            <div className="s-body">
              <div className="s-role">error</div>
              <div className="s-msg s-msg-dim">{row.detail}</div>
            </div>
          </div>
        )
    }
  }

  return (
    <>
      <div className="trace-facts">
        <span>
          <span className="k">status</span>
          <Badge kind={badge.kind}>{badge.label}</Badge>
        </span>
        <span>
          <span className="k">trigger</span>
          <TriggerPill trigger={run.trigger} />
        </span>
        <span>
          <span className="k">started</span>
          {timeOf(run.started_at)}
        </span>
        <span>
          <span className="k">duration</span>
          {durationOf(run.duration_ms)}
        </span>
        <span>
          <span className="k">cost</span>
          <b>{costOf(run.cost_usd)}</b>
        </span>
      </div>
      <div className="session-rows">
        <div className="s-row s-prompt">
          <span className="s-seq">#00</span>
          <RowDot kind="idle" />
          <div className="s-body">
            <div className="s-role">prompt <span className="s-tag">{prompt.triggerLabel}</span></div>
            <div className="s-msg">{(run.input ?? '').trim() || '(agent prompt)'}</div>
          </div>
        </div>
        {events === null && <div className="empty">loading events…</div>}
        {events?.length === 0 && <div className="empty">no events recorded</div>}
        {rows.map(renderRow)}
      </div>
      <div className="session-foot">
        <span>
          {eventCount} event{eventCount === 1 ? '' : 's'} · {textCount} text block{textCount === 1 ? '' : 's'} · {toolCount} tool call{toolCount === 1 ? '' : 's'}
        </span>
        <button type="button" className="btn-ghost-mini" onClick={() => setExpandedAll((v) => !v)}>
          {expandedAll ? 'Collapse all' : 'Expand all'}
        </button>
      </div>
      {run.output || run.error ? (
        <div className="trace-out">
          <div className="ph-mini">{run.error ? 'Error' : 'Final output'}</div>
          <div className="output-text">{run.error || run.output || ''}</div>
        </div>
      ) : null}
    </>
  )
}
