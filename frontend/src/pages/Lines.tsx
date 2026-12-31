import { useState } from 'react'
import { api } from '../lib/api'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { LineCard } from '../components/LineCard'
import { LineDetailPanel } from '../components/LineDetailPanel'
import { LineForm } from '../components/LineForm'
import { LineRoster } from '../components/LineRoster'
import { navigate } from '../lib/router'

/**
 * Lines workspace. The list and detail share one data load: desktop shows both
 * panes, while the route controls which pane is visible on small screens.
 */
export function Lines({ lineId }: { lineId?: string }) {
  const [creating, setCreating] = useState(false)
  const linesResource = usePollingResource(() => api.lines(), POLL_INTERVALS.normal)
  const operatorsResource = usePollingResource(() => api.operators(), POLL_INTERVALS.normal)
  const lines = linesResource.data
  const operators = operatorsResource.data ?? []
  const error = linesResource.error ?? operatorsResource.error

  const reload = () => {
    linesResource.reload()
    operatorsResource.reload()
  }
  const setError = (message: string) => {
    linesResource.setError(message)
    operatorsResource.setError(message)
  }
  const selectedLine = lineId ? lines?.find((line) => line.id === lineId) ?? null : lines?.[0] ?? null
  const activeLineIds = new Set((lines ?? []).map((line) => line.id))
  const unassignedOperators = operators.filter(
    (operator) => !operator.line_id || !activeLineIds.has(operator.line_id),
  )

  const handleDeleted = () => {
    if (lineId) navigate('/lines')
    reload()
  }

  return (
    <main className="content">
      <header className="flex flex-wrap items-center gap-x-3 gap-y-2 px-0.5 pt-0.5">
        <h1 className="m-0 font-display text-[22px] font-medium tracking-[0.01em] text-bright">Lines</h1>
        <span className="font-mono text-[9.5px] uppercase tracking-[0.1em] text-dim">
          {lines ? `${lines.length} line${lines.length === 1 ? '' : 's'} · organizational only` : 'organizational only'}
        </span>
        <button
          type="button"
          className="cursor-pointer ml-auto h-[34px] shrink-0 rounded-md border-0 bg-accent px-[15px] font-sans text-xs font-bold text-[#17332E] shadow-[0_0_14px_rgba(178,237,223,0.22)] transition-[filter] hover:brightness-110"
          onClick={() => setCreating(true)}
        >
          + Add line
        </button>
      </header>
      {error && (
        <div className="rounded-md border border-[rgba(255,122,122,0.35)] bg-[rgba(255,122,122,0.08)] px-3.5 py-[11px] text-[12.5px] font-semibold text-err" role="alert">
          {error}
        </div>
      )}
      {creating && (
        <section className="flex flex-col rounded-[10px] border border-line bg-panel p-[18px]">
          <LineForm
            lines={lines ?? []}
            operators={operators}
            onSaved={() => {
              setCreating(false)
              reload()
            }}
            onCancel={() => setCreating(false)}
          />
        </section>
      )}
      {lines === null && !error && (
        <div className="px-0.5 py-1.5 font-mono text-[10.5px] tracking-[0.06em] text-dim">loading lines…</div>
      )}
      {lines?.length === 0 && !creating && !lineId && (
        <div className="px-0.5 py-1.5 font-mono text-[10.5px] tracking-[0.06em] text-dim">no lines configured</div>
      )}
      {lines && (lines.length > 0 || lineId) && (
        <div className="grid min-w-0 grid-cols-1 gap-4 md:grid-cols-[minmax(260px,0.85fr)_minmax(0,1.35fr)]">
          <section
            className={`min-w-0 ${lineId ? 'hidden md:block' : 'block'}`}
            aria-label="Lines"
            data-testid="lines-list"
          >
            <div className="grid min-w-0 grid-cols-1 gap-3">
              {lines.map((line) => (
                <LineCard
                  key={line.id}
                  line={line}
                  operators={operators}
                  selected={selectedLine?.id === line.id}
                  onOpen={(id) => navigate(`/lines/${encodeURIComponent(id)}`)}
                />
              ))}
            </div>
            {unassignedOperators.length > 0 && (
              <div
                className="mt-3 rounded-[10px] border border-line bg-panel p-[14px]"
                data-testid="unassigned-operators"
              >
                <div className="mb-2 flex items-center justify-between gap-2">
                  <span className="font-display text-[15px] font-medium text-bright">Unassigned</span>
                  <span className="font-mono text-[9.5px] uppercase tracking-[0.12em] text-dim">
                    {unassignedOperators.length} operator{unassignedOperators.length === 1 ? '' : 's'}
                  </span>
                </div>
                <LineRoster
                  operatorIds={unassignedOperators.map((operator) => operator.id)}
                  operators={operators}
                />
              </div>
            )}
          </section>
          <section
            className={`min-w-0 ${lineId ? 'block' : 'hidden md:block'}`}
            aria-label="Line details"
            data-testid="line-detail-pane"
          >
            {lineId && (
              <button type="button" className="back-link mb-3 md:hidden" onClick={() => navigate('/lines')}>
                ← Back to lines
              </button>
            )}
            {selectedLine ? (
              <LineDetailPanel
                line={selectedLine}
                lines={lines}
                operators={operators}
                onReload={reload}
                onError={setError}
                onDeleted={handleDeleted}
              />
            ) : (
              <div className="rounded-[10px] border border-line bg-panel px-[18px] py-[22px] font-mono text-[11px] text-dim">
                {lineId ? 'Line not found.' : 'Select a Line to view its operators.'}
              </div>
            )}
          </section>
        </div>
      )}
    </main>
  )
}
