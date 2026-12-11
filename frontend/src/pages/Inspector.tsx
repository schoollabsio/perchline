import { useCallback, useEffect, useState } from 'react'
import { api, type AgentView, type Run, type RunEvent } from '../lib/api'
import { Badge, statusToBadge } from '../components/Badge'
import { StatusDot, statusToDot } from '../components/StatusDot'
import { EventRow } from '../components/EventRow'
import { Panel } from '../components/Panel'
import { groupRunEvents, renderPrompt } from '../lib/events'
import { TriggerPill } from '../components/TriggerPill'
import { costOf, durationOf, shortId, timeOf } from '../lib/format'


/**
 * MVP·02 — combined inspectability screen: agents · runs · session trace.
 * Live polling (4s for the lists, 2s for the trace) so an in-flight run fills in
 * its events — and terminal runs stay fresh instead of going stale.
 */
export function Inspector({ pendingRunId }: { pendingRunId?: string | null }) {
  const [agents, setAgents] = useState<AgentView[] | null>(null)
  const [runs, setRuns] = useState<Run[] | null>(null)
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [run, setRun] = useState<Run | null>(null)
  const [events, setEvents] = useState<RunEvent[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [confirmingStop, setConfirmingStop] = useState<string | null>(null)

  const loadAgentsRuns = useCallback(async () => {
    try {
      const [a, r] = await Promise.all([api.agents(), api.runs(8)])
      setAgents(a)
      setRuns(r)
      setError(null)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }, [])

  useEffect(() => {
    loadAgentsRuns()
    const t = setInterval(loadAgentsRuns, 4000)
    return () => clearInterval(t)
  }, [loadAgentsRuns])

  // Default selection: the newest run. Once set, the selection sticks.
  // A message sent from the dialog jumps the trace to the new run.
  useEffect(() => {
    if (pendingRunId) setSelectedId(pendingRunId)
  }, [pendingRunId])
  useEffect(() => {
    if (runs && runs.length > 0 && !selectedId) setSelectedId(runs[0].id)
  }, [runs, selectedId])

  // Trace load — polls on a fixed cadence (2s), continuously, so the panel
  // stays fresh whether the run is in flight or terminal.
  useEffect(() => {
    if (!selectedId) {
      setRun(null)
      setEvents(null)
      return
    }
    let alive = true
    const load = async () => {
      try {
        const [r, ev] = await Promise.all([api.run(selectedId), api.events(selectedId)])
        if (!alive) return
        setRun(r)
        setEvents(ev)
      } catch (e) {
        if (alive) setError(e instanceof Error ? e.message : String(e))
      }
    }
    load()
    const timer = setInterval(load, 2000)
    return () => {
      alive = false
      clearInterval(timer)
    }
  }, [selectedId])

  const isActive = (r: Run | null) => !!r && (r.status === 'pending' || r.status === 'running')

  // Auto-cancel the confirm state after a few seconds so a stale "Confirm?"
  // button doesn't linger.
  useEffect(() => {
    if (!confirmingStop) return
    const t = setTimeout(() => setConfirmingStop(null), 5000)
    return () => clearTimeout(t)
  }, [confirmingStop])

  const stopRun = async (id: string) => {
    if (confirmingStop !== id) {
      setConfirmingStop(id)
      return
    }
    setConfirmingStop(null)
    try {
      await api.stop(id)
      loadAgentsRuns()
      if (selectedId === id) {
        const [r, ev] = await Promise.all([api.run(id), api.events(id)])
        setRun(r)
        setEvents(ev)
      }
    } catch {
      // allow retry
    }
  }

  const agentName = (id: string) => agents?.find((a) => a.id === id)?.name ?? id
  const runningCount = agents?.reduce((n, a) => n + (a.running ?? 0), 0) ?? 0

  const traceStatus = run?.status ?? null
  const badge = statusToBadge(traceStatus)

  // Group the raw stream into one row per assistant text block — the trace
  // shows messages, not streamed chunks.
  const traceRows = run
    ? groupRunEvents(events ?? [], {
        durationLabel: durationOf(run.duration_ms),
        statusLabel: run.status,
      })
    : []

  return (
    <main className="content">
      <div className="inspect-body">
        {/* ---- agents ---- */}
        <Panel title="Agents" right={agents ? `${agents.length} · ${runningCount} running` : '…'}>
          <div className="agent-rows">
            {agents === null && <div className="empty">loading agents…</div>}
            {agents?.length === 0 && <div className="empty">no agents configured</div>}
            {agents?.map((a) => {
              const running = (a.running ?? 0) > 0
              const dot = running ? 'run' : statusToDot(a.last_run?.status)
              const label = running ? 'running' : a.last_run?.status ?? 'idle'
              return (
                <div key={a.id} className="agent-row" title={a.name}>
                  <span className="ag-badge">{a.name.trim().charAt(0).toUpperCase() || '·'}</span>
                  <span className="agent-name">{a.name}</span>
                  <span className="agent-status">
                    <StatusDot kind={dot} />
                    {label}
                  </span>
                </div>
              )
            })}
          </div>
        </Panel>

        {/* ---- right column ---- */}
        <div className="inspect-right">
          {/* runs */}
          <Panel title="Runs" right={runs ? `${runs.length} recent` : '…'}>
            <div className="run-lines">
              {runs === null && <div className="empty">loading runs…</div>}
              {runs?.length === 0 && <div className="empty">no runs yet</div>}
              {runs?.map((r) => {
                const b = statusToBadge(r.status)
                const selected = r.id === selectedId
                return (
                  <div
                    key={r.id}
                    className={`run-line ${selected ? 'selected' : ''}`}
                    title={`${r.id} · ${r.status}`}
                  >
                    <button
                      type="button"
                      className="run-line-main"
                      onClick={() => setSelectedId(r.id)}
                    >
                      <span className="rid">{shortId(r.id)}</span>
                      <span className="agent">{agentName(r.agent_id)}</span>
                      <TriggerPill compact trigger={r.trigger} />
                      <span className="when" title={r.started_at ?? ''}>{timeOf(r.started_at)}</span>
                      <span className="dur">{durationOf(r.duration_ms)}</span>
                      <Badge kind={b.kind}>{b.label}</Badge>
                    </button>
                    {isActive(r) && (
                      <button
                        type="button"
                        className={`run-stop ${confirmingStop === r.id ? 'confirming' : ''}`}
                        onClick={() => stopRun(r.id)}
                        title={confirmingStop === r.id ? 'Click again to confirm stop' : 'Stop run'}
                      >
                        {confirmingStop === r.id ? 'Confirm?' : 'Stop'}
                      </button>
                    )}
                  </div>
                )
              })}
            </div>
          </Panel>

          {/* trace */}
          <Panel
            title="Session trace"
            right={
              <span className="trace-right">
                {run ? `${shortId(run.id)} · ${durationOf(run.duration_ms)}` : '…'}
                {run && isActive(run) && (
                  <button
                    type="button"
                    className={`run-stop ${confirmingStop === run.id ? 'confirming' : ''}`}
                    onClick={() => stopRun(run.id)}
                    title={confirmingStop === run.id ? 'Click again to confirm stop' : 'Stop run'}
                  >
                    {confirmingStop === run.id ? 'Confirm stop' : 'Stop'}
                  </button>
                )}
              </span>
            }
          >
            {run ? (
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
                <div className="event-rows">
                  <EventRow seq={0} event={renderPrompt(run.input, run.trigger)} />
                  {events === null && <div className="empty">loading events…</div>}
                  {events?.length === 0 && <div className="empty">no events recorded</div>}
                  {traceRows.map((row) => (
                    <EventRow
                      key={`${row.seq}-${row.event.label}`}
                      seq={row.seq}
                      event={row.event}
                    />
                  ))}
                </div>
                {run.output || run.error ? (
                  <div className="trace-out">
                    <div className="ph-mini">{run.error ? 'Error' : 'Final output'}</div>
                    <div className="output-text">{run.error || run.output || ''}</div>
                  </div>
                ) : null}
              </>
            ) : (
              <div className="empty">{error ? error : 'select a run'}</div>
            )}
          </Panel>
        </div>
      </div>
    </main>
  )
}
