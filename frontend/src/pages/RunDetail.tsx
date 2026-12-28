import { useEffect, useState } from 'react'
import { api, type OperatorView, type Run } from '../lib/api'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { useFormSubmit } from '../lib/useFormSubmit'
import { useTimedConfirm } from '../lib/useTimedConfirm'
import { Badge, statusToBadge } from '../components/Badge'
import { TriggerPill } from '../components/TriggerPill'
import { SessionCard } from '../components/SessionCard'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { Avatar } from '../components/library/Avatar'
import { costOf, durationOf, timeOf } from '../lib/format'
import { navigate } from '../lib/router'

function isActive(run: Run | null): boolean {
  return !!run && (run.status === 'pending' || run.status === 'running')
}

/**
 * Run detail — one page for one run: banner (operator · meta · actions), a fact
 * strip (status · trigger · events · duration · cost · operator), then the session
 * rendered as a document — the final assistant message for completed runs, the
 * full chat otherwise.
 */
export function RunDetail({ runId }: { runId: string }) {
  const [operators, setOperators] = useState<OperatorView[] | null>(null)

  const { data, error: loadError, reload } = usePollingResource(
    async () => {
      const [run, events] = await Promise.all([api.run(runId), api.events(runId)])
      return { run, events }
    },
    POLL_INTERVALS.fast,
    { deps: [runId] },
  )

  // The stop request and the message it can fail with, owned by the lib layer:
  // no per-page busy flag and no per-page try/catch. `submit` is the runner,
  // renamed here because this page already owns a `run` record.
  const { saving, error: writeError, run: submit } = useFormSubmit()
  // Stopping is destructive, so it asks first — and the ask gives up on its own.
  const { pending, fire } = useTimedConfirm()

  // The banner shows the most recent failure: a write's own error wins over a
  // load's, because a write is the action the user just took.
  const error = writeError ?? loadError

  const run = data?.run ?? null
  const events = data?.events ?? null
  const operator = operators?.find((a) => a.id === run?.operator_id) ?? null

  useEffect(() => {
    api.operators().then(setOperators).catch(() => setOperators([]))
  }, [])

  const stopRun = async () => {
    await submit(async () => {
      await api.stop(runId)
      reload()
    })
  }

  const active = isActive(run)
  const badge = statusToBadge(run?.status)
  const [bg, fg] = avatarPalette(operator?.id ?? run?.operator_id ?? '?')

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

      {error && (
        <div className="agents-error" role="alert">
          {error}
        </div>
      )}

      <section className="detail-head">
        <div className="detail-banner">
          <Avatar letter={avatarLetter(operator?.name ?? run.operator_id)} color={bg} fg={fg} size="lg" />
          <div className="detail-main">
            <div className="detail-kicker">{active ? 'running' : run.status}</div>
            <div className="detail-title">{operator?.name ?? run.operator_id}</div>
            <div className="detail-meta">
              <span><b>model</b> {operator?.model ?? '—'}</span>
              <span><b>provider</b> {operator?.provider ?? '—'}</span>
              <span><b>started</b> {timeOf(run.started_at) || '—'}</span>
              <span><b>duration</b> {durationOf(run.duration_ms)}</span>
            </div>
          </div>
          <div className="detail-actions">
            <Badge kind={badge.kind}>{badge.label}</Badge>
            <div className="hero-actions">
              <a
                className="btn-dl"
                href={`/v2/runs/${encodeURIComponent(run.id)}/session.jsonl`}
                download={`${run.id}.session.jsonl`}
              >
                <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                  <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" />
                  <polyline points="7 10 12 15 17 10" />
                  <line x1="12" x2="12" y1="15" y2="3" />
                </svg>
                Download session
              </a>
              {active && (
                <button
                  type="button"
                  className={`run-stop ${pending ? 'confirming' : ''}`}
                  onClick={() => fire(stopRun)}
                  disabled={saving}
                  title={saving ? 'Stopping…' : pending ? 'Click again to confirm stop' : 'Stop run'}
                >
                  {saving ? 'Stopping…' : pending ? 'Confirm stop' : 'Stop'}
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
            <div className="k">Operator</div>
            <div className="v">{operator?.name ?? run.operator_id}</div>
          </div>
        </div>
      </section>

      <SessionCard run={run} events={events} />
    </main>
  )
}
