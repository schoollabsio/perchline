import type { AgentView } from './api'

/** Short one-line schedule label shared by the inspector grid and the /agents page. */
export function scheduleLabel(a: AgentView): string {
  const s = a.schedule
  if (!s) return '—'
  if (s.cron) return `cron · ${s.cron}`
  if (s.interval) return `every ${s.interval}`
  if (s.input) return s.input
  return '—'
}
