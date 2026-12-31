import { useEffect, useState } from 'react'
import { api, type LineView, type Provider } from '../lib/api'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { OperatorsGrid } from '../components/OperatorsGrid'
import { OperatorForm } from '../components/OperatorForm'
import { navigate } from '../lib/router'

/** Operators — every operator on one page, editable in place. */
export function Operators() {
  const [providers, setProviders] = useState<Provider[]>([])
  const [lines, setLines] = useState<LineView[]>([])
  const [creating, setCreating] = useState(false)
  const { data: operators, error, reload: loadOperators } = usePollingResource(
    () => api.operators(),
    POLL_INTERVALS.normal,
  )

  useEffect(() => {
    api
      .providers()
      .then(setProviders)
      .catch(() => setProviders([]))
    api
      .lines()
      .then(setLines)
      .catch(() => setLines([]))
  }, [])

  return (
    <main className="content">
      {/* Page header: title, count and the add button live on one wrapping row, so
          the header reflows instead of pushing the page into horizontal scroll at
          narrow viewports. */}
      <header className="flex flex-wrap items-center gap-x-3 gap-y-2 px-0.5 pt-0.5">
        <h1 className="m-0 font-display text-[22px] font-medium tracking-[0.01em] text-bright">Operators</h1>
        <span className="font-mono text-[9.5px] uppercase tracking-[0.1em] text-dim">
          {operators ? `${operators.length} operator${operators.length === 1 ? '' : 's'} · effective config` : 'effective config'}
        </span>
        <button
          type="button"
          className="cursor-pointer ml-auto h-[34px] shrink-0 rounded-md border-0 bg-accent px-[15px] font-sans text-xs font-bold text-[#17332E] shadow-[0_0_14px_rgba(178,237,223,0.22)] transition-[filter] hover:brightness-110"
          onClick={() => setCreating(true)}
        >
          + Add operator
        </button>
      </header>
      {error && (
        <div
          className="rounded-md border border-[rgba(255,122,122,0.35)] bg-[rgba(255,122,122,0.08)] px-3.5 py-[11px] text-[12.5px] font-semibold text-err"
          role="alert"
        >
          {error}
        </div>
      )}
      {creating && (
        <section className="flex flex-col rounded-[10px] border border-line bg-panel p-[18px]">
          <OperatorForm
            providers={providers}
            lines={lines}
            onSaved={() => {
              setCreating(false)
              loadOperators()
            }}
            onCancel={() => setCreating(false)}
          />
        </section>
      )}
      {operators === null && (
        <div className="px-0.5 py-1.5 font-mono text-[10.5px] tracking-[0.06em] text-dim">loading operators…</div>
      )}
      {operators?.length === 0 && !creating && (
        <div className="px-0.5 py-1.5 font-mono text-[10.5px] tracking-[0.06em] text-dim">no operators configured</div>
      )}
      {operators && operators.length > 0 && (
        <OperatorsGrid operators={operators} onOpen={(id) => navigate(`/operators/${encodeURIComponent(id)}`)} />
      )}
    </main>
  )
}
