// Trigger pill — distinguishes where a run came from:
// external (webhook — external system) · local (http — the UI) · schedule (cron).
const LABEL: Record<string, string> = {
  delegate: 'operator → operator',
  webhook: 'external',
  http: 'local',
  schedule: 'schedule',
}

const TITLE: Record<string, string> = {
  delegate: 'delegate — invoked by another operator',
  webhook: 'webhook — invoked by an external system',
  http: 'http — invoked locally',
  schedule: 'schedule — triggered by cron',
}

export function TriggerPill({ trigger, compact }: { trigger: string; compact?: boolean }) {
  const kind = trigger === 'webhook' ? 'external' : trigger === 'schedule' ? 'schedule' : trigger === 'delegate' ? 'delegate' : 'local'
  const label = LABEL[trigger] ?? trigger ?? '—'
  const title = TITLE[trigger] ?? `trigger: ${trigger}`
  return (
    <span className={`trg trg-${kind}${compact ? ' compact' : ''}`} title={title}>
      {label}
    </span>
  )
}
