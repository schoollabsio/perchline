import { useCallback, useEffect, useState } from 'react'
import { api, type AgentView, type Run, type RunEvent } from '../lib/api'
import { Badge, statusToBadge } from '../components/Badge'
import { TriggerPill } from '../components/TriggerPill'
import { buildSessionRows, promptRow, type SessionRow } from '../lib/session'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { Avatar } from '../components/library/Avatar'
import { costOf, durationOf, shortId, timeOf } from '../lib/format'
import { navigate } from '../lib/router'

function isActive(run: Run | null): boolean {
  return !!run && (run.status === 'pending' || run.status === 'running')
}

function RowDot({ kind }: { kind: 'text' | 'tool' | 'sys' | 'done' | 'err' }) {
  return <span className={`tdot td-${kind}`} aria-hidden="true" />
}

/**
 * Run detail — one page for one run: banner (agent · meta · actions), a fact
 * strip (status · trigger · events · duration · cost · agent), then the
 * full session trace as a timeline.
 */
export function RunDetail({ runId }: { runId: string }) {
  const [run, setRun] = useState<Run | null>(null)
  const [events, setEvents] = useState<RunEvent[] | null>(null)
  const [agents, setAgents] = useState<AgentView[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [confirmingStop, setConfirmingStop] = useState(false)
  const [expandedAll, setExpandedAll] = useState(false)
  const [openRows, setOpenRows] = useState<Set<number>>(new Set())

  const agent = agents?.find((a) => a.id === run?.agent_id) ?? null

  const load = useCallback(async () => {
    try {
      const [r, ev] = await Promise.all([api.run(runId), api.events(runId)])
      setRun(r)
      setEvents(ev)
      setError(null)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }, [runId])

  useEffect(() => {
    api.agents().then(setAgents).catch(() => setAgents([]))
  }, [])

  useEffect(() => {
    load()
    const t = setInterval(load, 2000)
    return () => clearInterval(t)
  }, [load])

  // Auto-cancel the stop confirm after a few seconds.
  useEffect(() => {
    if (!confirmingStop) return
    const t = setTimeout(() => setConfirmingStop(false), 5000)
    return () => clearTimeout(t)
  }, [confirmingStop])

  const stopRun = async () => {
    if (!confirmingStop) {
      setConfirmingStop(true)
      return
    }
    setConfirmingStop(false)
    try {
      await api.stop(runId)
      await load()
    } catch {
      // allow retry
    }
  }

  const toggle = (seq: number) => {
    setOpenRows((prev) => {
      const next = new Set(prev)
      if (next.has(seq)) next.delete(seq)
      else next.add(seq)
      return next
    })
  }

  const renderTraceRow = (row: SessionRow) => {
    switch (row.kind) {
      case 'text':
        return (
          <div className="trace-row" key={`t-${row.seq}`}>
            <span className="tl-left">#{String(row.seq).padStart(2, '0')}</span>
            <span className="rail-dot"><RowDot kind="text" /></span>
            <div className="trace-body">
              <div className="trace-head"><span className="trace-role">assistant</span></div>
              <div className="trace-msg">{row.full}</div>
            </div>
          </div>
        )
      case 'tool': {
        const open = expandedAll || openRows.has(row.seq)
        const summary = [row.name, row.args ? row.args.replace(/\s+/g, ' ').slice(0, 140) : '']
          .filter(Boolean)
          .join(' · ')
        return (
          <div className="trace-row" key={`tool-${row.seq}`}>
            <span className="tl-left">#{String(row.seq).padStart(2, '0')}</span>
            <span className="rail-dot"><RowDot kind="tool" /></span>
            <div className="trace-body">
              <button
                type="button"
                className="trace-toolrow"
                title={open ? 'Click to collapse' : 'Click to expand args and result'}
                onClick={() => toggle(row.seq)}
              >
                <span className="trace-head">
                  <span className="trace-role">tool</span>
                  <span className="tag">{row.name}</span>
                </span>
                <span className="trace-msg">{summary}</span>
                <span className={`s-pill ${row.result === null ? 's-pill-run' : row.isError ? 's-pill-err' : 's-pill-ok'}`}>
                  {row.result === null ? 'pending' : row.isError ? 'error' : 'ok'}
                </span>
              </button>
              {open && (
                <>
                  {row.args ? <pre className="rt-pre">{row.args}</pre> : null}
                  {row.result !== null ? (
                    <pre className="rt-pre">{row.result}</pre>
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
          <div className="trace-row" key={`c-${row.seq}`}>
            <span className="tl-left">#{String(row.seq).padStart(2, '0')}</span>
            <span className="rail-dot"><RowDot kind="done" /></span>
            <div className="trace-body">
              <div className="trace-head"><span className="trace-role">agent settled</span></div>
              <div className="trace-msg">{row.detail}</div>
            </div>
          </div>
        )
      case 'missed':
        return (
          <div className="trace-row" key={`m-${row.seq}`}>
            <span className="tl-left">#{String(row.seq).padStart(2, '0')}</span>
            <span className="rail-dot"><RowDot kind="sys" /></span>
            <div className="trace-body">
              <div className="trace-head"><span className="trace-role">missed</span></div>
              <div className="trace-msg">{row.detail}</div>
            </div>
          </div>
        )
      case 'error':
        return (
          <div className="trace-row" key={`e-${row.seq}`}>
            <span className="tl-left">#{String(row.seq).padStart(2, '0')}</span>
            <span className="rail-dot"><RowDot kind="err" /></span>
            <div className="trace-body">
              <div className="trace-head"><span className="trace-role">error</span></div>
              <div className="trace-msg">{row.detail}</div>
            </div>
          </div>
        )
    }
  }

  const active = isActive(run)
  const badge = statusToBadge(run?.status)
  const [bg, fg] = avatarPalette(agent?.id ?? run?.agent_id ?? '?')
  const prompt = promptRow(run?.input, run?.trigger ?? '')
  const rows = run ? buildSessionRows(events ?? [], { durationLabel: durationOf(run.duration_ms), statusLabel: run.status }) : []
  const textCount = rows.filter((r) => r.kind === 'text').length
  const toolCount = rows.filter((r) => r.kind === 'tool').length

  if (!run) {
    return (
      <main className="content">
        <a
          className="back-link"
          href="/"
          onClick={(e) => {
            e.preventDefault()
            navigate('/')
          }}
        >
          ← Back to inspector
        </a>
        <div className="empty">{error ?? 'loading run…'}</div>
      </main>
    )
  }

  return (
    <main className="content detail-page">
      <a
        className="back-link"
        href="/"
        onClick={(e) => {
          e.preventDefault()
          navigate('/')
        }}
      >
        ← Back to inspector
      </a>

      <section className="detail-head">
        <div className="detail-banner">
          <Avatar letter={avatarLetter(agent?.name ?? run.agent_id)} color={bg} fg={fg} size="lg" />
          <div className="detail-main">
            <div className="detail-kicker">{active ? 'running' : run.status}</div>
            <div className="detail-title">{agent?.name ?? run.agent_id}</div>
            <div className="detail-meta">
              <span><b>model</b> {agent?.model ?? '—'}</span>
              <span><b>provider</b> {agent?.provider ?? '—'}</span>
              <span><b>started</b> {timeOf(run.started_at) || '—'}</span>
              <span><b>duration</b> {durationOf(run.duration_ms)}</span>
            </div>
          </div>
          <div className="detail-actions">
            <Badge kind={badge.kind}>{badge.label}</Badge>
            <div className="hero-actions">
              <a
                className="btn-dl"
                href={`/v1/runs/${encodeURIComponent(run.id)}/session.jsonl`}
                download={`${run.id}.session.jsonl`}
              >
                ⬇ Download session
              </a>
              {active && (
                <button
                  type="button"
                  className={`run-stop ${confirmingStop ? 'confirming' : ''}`}
                  onClick={stopRun}
                  title={confirmingStop ? 'Click again to confirm stop' : 'Stop run'}
                >
                  {confirmingStop ? 'Confirm stop' : 'Stop'}
                </button>
              )}
            </div>
          </div>
        </div>
        <div className="facts">
          <div className="fact">
            <div className="k">Status</div>
            <div className="v"><Badge kind={badge.kind}>{badge.label}</Badge></div>
          </div>
          <div className="fact">
            <div className="k">Trigger</div>
            <div className="v"><TriggerPill trigger={run.trigger} /></div>
          </div>
          <div className="fact">
            <div className="k">Events</div>
            <div className="v mono">{events?.length ?? 0}</div>
          </div>
          <div className="fact">
            <div className="k">Duration</div>
            <div className="v mono">{durationOf(run.duration_ms)}</div>
          </div>
          <div className="fact">
            <div className="k">Cost</div>
            <div className="v mono">{costOf(run.cost_usd)}</div>
          </div>
          <div className="fact">
            <div className="k">Agent</div>
            <div className="v">{agent?.name ?? run.agent_id}</div>
          </div>
        </div>
      </section>

      <div className="trace-card">
        <div className="trace-card-head">
          <span className="t">Full session</span>
          <span className="ct">{events?.length ?? 0} events · {shortId(run.id)}</span>
        </div>
        <div className="trace-list">
          <div className="trace-row">
            <span className="tl-left">#00</span>
            <span className="rail-dot"><RowDot kind="sys" /></span>
            <div className="trace-body">
              <div className="trace-head">
                <span className="trace-role">prompt</span>
                <span className="tag">{prompt.triggerLabel}</span>
              </div>
              <div className="trace-msg">{(run.input ?? '').trim() || '(agent prompt)'}</div>
            </div>
          </div>
          {events === null && <div className="empty">loading events…</div>}
          {events?.length === 0 && <div className="empty">no events recorded</div>}
          {rows.map(renderTraceRow)}
        </div>
        <div className="trace-foot">
          <span>
            {events?.length ?? 0} events · {textCount} text · {toolCount} tool
          </span>
          <button type="button" className="btn-ghost-mini" onClick={() => setExpandedAll((v) => !v)}>
            {expandedAll ? 'Collapse all' : 'Expand all'}
          </button>
        </div>
      </div>

      {run.output || run.error ? (
        <div className="trace-out">
          <div className="ph-mini">{run.error ? 'Error' : 'Final output'}</div>
          <div className="output-text">{run.error || run.output || ''}</div>
        </div>
      ) : null}
    </main>
  )
}
