import { useEffect, useState, type ReactNode } from 'react'
import { api, type OperatorView, type Run } from '../lib/api'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { useMutation } from '../lib/useMutation'
import { useTimedConfirm } from '../lib/useTimedConfirm'
import { Badge, statusToBadge } from '../components/Badge'
import { TriggerPill } from '../components/TriggerPill'
import { SessionCard } from '../components/SessionCard'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { Avatar } from '../components/library/Avatar'
import { costOf, durationOf, timeOf } from '../lib/format'
import { navigate } from '../lib/router'
import { ErrorBanner } from '../components/ErrorBanner'

function isActive(run: Run | null): boolean {
  return !!run && (run.status === 'pending' || run.status === 'running')
}

/* ---- page styling ----
 * Every rule on this screen is a Tailwind utility, mobile-first, so the whole run
 * detail experience fits inside the viewport at phone widths: the banner stacks
 * (avatar on top, then the title block, then the controls), the meta line wraps, the
 * status badge and both run controls wrap instead of being clipped, and the facts
 * strip goes from two columns to three to six as the viewport grows. Long operator
 * names and model/provider values truncate or wrap, so the page never scrolls
 * sideways.
 */

const backCls =
  'inline-flex items-center gap-1.5 text-[11.5px] font-semibold text-dim no-underline transition-colors duration-150 hover:text-bright'

const bannerCls =
  'flex flex-col gap-4 border-b border-line bg-bg-2 px-4 py-4 sm:px-[22px] sm:py-[18px] lg:grid lg:grid-cols-[48px_minmax(0,1fr)_auto] lg:items-center lg:gap-[18px]'

const kickerCls = 'mb-[5px] font-mono text-[9.5px] font-bold uppercase tracking-[0.18em] text-accent'

const titleCls = 'mb-1.5 break-words font-display text-[22px] font-medium tracking-[0.01em] text-bright'

const metaCls = 'flex flex-wrap gap-x-3.5 gap-y-1 text-[11.5px] text-dim'

const actionsCls = 'flex min-w-0 flex-wrap items-center justify-end gap-2.5'

const downloadCls =
  'inline-flex h-8 shrink-0 items-center gap-[7px] rounded-md border border-line-2 bg-transparent px-3.5 text-[11.5px] font-semibold tracking-[0.02em] text-text no-underline transition-colors duration-150 hover:border-accent-2 hover:bg-[rgba(108,169,168,0.08)] hover:text-bright'

const stopIdleCls =
  'border-[rgba(255,122,122,0.4)] bg-transparent text-err hover:border-err hover:bg-[rgba(255,122,122,0.08)]'

const stopConfirmCls = 'border-[#c23047] bg-[#c23047] text-white'

const stopBtnCls =
  'shrink-0 cursor-pointer rounded-md border px-2.5 py-1 font-mono text-[10.5px] font-semibold tracking-[0.06em] transition-colors duration-150'

const factKeyCls = 'mb-1.5 font-mono text-[9px] font-bold uppercase tracking-[0.16em] text-dim'

const factValCls = 'min-w-0 truncate text-[13px] font-semibold text-bright'

const factValMonoCls = 'min-w-0 truncate font-mono text-[11px] font-semibold text-bright'

/** One fact cell in the strip below the banner. */
function Fact({ k, mono = false, children }: { k: string; mono?: boolean; children: ReactNode }) {
  return (
    <div className="min-w-0 bg-panel px-3 py-[13px] sm:px-4">
      <div className={factKeyCls}>{k}</div>
      <div className={mono ? factValMonoCls : factValCls}>{children}</div>
    </div>
  )
}

/**
 * Run detail — one page for one run: banner (operator · meta · actions), a fact
 * strip (status · trigger · events · duration · cost · operator), then the session
 * rendered as a document — the final assistant message for completed runs, the
 * full chat otherwise.
 */
export function RunDetail({ runId }: { runId: string }) {
  const [operators, setOperators] = useState<OperatorView[] | null>(null)

  const { data, error: loadError, reload: load } = usePollingResource(
    async () => {
      const [run, events] = await Promise.all([api.run(runId), api.events(runId)])
      return { run, events }
    },
    POLL_INTERVALS.fast,
    { deps: [runId] },
  )

  const { busy, error: writeError, run: submit } = useMutation()
  const { confirming, begin, end } = useTimedConfirm()

  // The banner shows the newest failure on the screen: a write before the loader.
  const error = writeError ?? loadError

  const run = data?.run ?? null
  const events = data?.events ?? null
  const operator = operators?.find((a) => a.id === run?.operator_id) ?? null

  useEffect(() => {
    api.operators().then(setOperators).catch(() => setOperators([]))
  }, [])

  const stopRun = async () => {
    if (!confirming) {
      begin()
      return
    }
    end()
    await submit(async () => {
      await api.stop(runId)
      await load()
    })
  }

  const back = (
    <a
      className={backCls}
      href="/"
      onClick={(e) => {
        e.preventDefault()
        navigate('/')
      }}
    >
      ← Back to inspector
    </a>
  )

  const active = isActive(run)
  const badge = statusToBadge(run?.status)
  const [bg, fg] = avatarPalette(operator?.id ?? run?.operator_id ?? '?')

  if (!run) {
    return (
      <main className="content">
        {back}
        <div className="empty">{error ?? 'loading run…'}</div>
      </main>
    )
  }

  return (
    <main className="content">
      <div className="flex min-w-0 flex-col gap-4">
        {back}

        <ErrorBanner message={error} />

        <section className="flex flex-col overflow-hidden rounded-[10px] border border-line bg-panel">
          <div className={bannerCls}>
            <Avatar letter={avatarLetter(operator?.name ?? run.operator_id)} color={bg} fg={fg} size="lg" />
            <div className="min-w-0">
              <div className={kickerCls}>{active ? 'running' : run.status}</div>
              <div className={titleCls}>{operator?.name ?? run.operator_id}</div>
              <div className={metaCls}>
                <span><b className="mr-[5px] font-semibold text-text">model</b> {operator?.model ?? '—'}</span>
                <span><b className="mr-[5px] font-semibold text-text">provider</b> {operator?.provider ?? '—'}</span>
                <span><b className="mr-[5px] font-semibold text-text">started</b> {timeOf(run.started_at) || '—'}</span>
                <span><b className="mr-[5px] font-semibold text-text">duration</b> {durationOf(run.duration_ms)}</span>
              </div>
            </div>
            <div className={actionsCls}>
              <Badge kind={badge.kind}>{badge.label}</Badge>
              <a
                className={downloadCls}
                href={`/v2/runs/${encodeURIComponent(run.id)}/session.jsonl`}
                download={`${run.id}.session.jsonl`}
              >
                <svg
                  className="shrink-0"
                  width="16"
                  height="16"
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="2"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                  aria-hidden="true"
                >
                  <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" />
                  <polyline points="7 10 12 15 17 10" />
                  <line x1="12" x2="12" y1="15" y2="3" />
                </svg>
                Download session
              </a>
              {active && (
                <button
                  type="button"
                  className={`${stopBtnCls} ${confirming ? stopConfirmCls : stopIdleCls}`}
                  onClick={stopRun}
                  disabled={busy}
                  title={confirming ? 'Click again to confirm stop' : 'Stop run'}
                >
                  {busy ? 'Stopping…' : confirming ? 'Confirm stop' : 'Stop'}
                </button>
              )}
            </div>
          </div>
          {/* Facts strip: two columns on phones, three at sm/md, the full six at lg —
              so no value is ever compressed into an unreadable sliver. */}
          <div className="grid grid-cols-2 gap-px bg-line sm:grid-cols-3 lg:grid-cols-6">
            <Fact k="Status">
              <Badge kind={badge.kind}>{badge.label}</Badge>
            </Fact>
            <Fact k="Trigger">
              <TriggerPill trigger={run.trigger} />
            </Fact>
            <Fact k="Events" mono>{events?.length ?? 0}</Fact>
            <Fact k="Duration" mono>{durationOf(run.duration_ms)}</Fact>
            <Fact k="Cost" mono>{costOf(run.cost_usd)}</Fact>
            <Fact k="Operator">{operator?.name ?? run.operator_id}</Fact>
          </div>
        </section>

        <SessionCard run={run} events={events} />
      </div>
    </main>
  )
}
