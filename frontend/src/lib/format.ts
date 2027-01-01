// Display formatters.

/** Local HH:MM:SS for an ISO timestamp (blank if missing). */
export function timeOf(iso: string | null | undefined): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (isNaN(d.getTime())) return ''
  return d.toLocaleTimeString('en-GB', { hour12: false })
}

/** Short wall-clock duration, e.g. 1.1s / 30.0s / 1m12s. */
export function durationOf(ms: number | null | undefined): string {
  if (ms === null || ms === undefined) return '—'
  if (ms < 1000) return `${ms}ms`
  const sec = ms / 1000
  if (sec < 60) return `${sec.toFixed(1)}s`
  const m = Math.floor(sec / 60)
  const s = Math.floor(sec % 60)
  return `${m}m${s.toString().padStart(2, '0')}s`
}

/** $0.002-style cost (2 decimal places is not enough for small runs). */
export function costOf(usd: number | null | undefined): string {
  if (usd === null || usd === undefined) return '—'
  if (usd === 0) return '$0.00'
  return `$${usd.toFixed(3)}`
}

/** First 8 chars of a run id — enough to scan. */
export function shortId(id: string): string {
  return id?.slice(0, 8) ?? ''
}

/** Truncate a detail string with an ellipsis. */
export function truncate(s: string, n = 90): string {
  const t = (s ?? '').trim().replace(/\s+/g, ' ')
  return t.length <= n ? t : `${t.slice(0, n - 1)}…`
}

/** Local HH:MM for an ISO timestamp (blank if missing). */
export function hhmmOf(iso: string | null | undefined): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (isNaN(d.getTime())) return ''
  return d.toLocaleTimeString('en-GB', { hour12: false, hour: '2-digit', minute: '2-digit' })
}

/** Short weekday + local HH:MM, e.g. "Mon 14:32" (blank if missing). */
export function dayTimeOf(iso: string | null | undefined): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (isNaN(d.getTime())) return ''
  const day = d.toLocaleDateString('en-GB', { weekday: 'short' })
  const time = d.toLocaleTimeString('en-GB', { hour12: false, hour: '2-digit', minute: '2-digit' })
  return `${day} ${time}`
}

/** True when the value is a non-empty, parseable timestamp (Go zero-date excluded). */
export function hasTime(iso: string | null | undefined): boolean {
  if (!iso || iso.startsWith('0001-01-01')) return false
  return !Number.isNaN(new Date(iso).getTime())
}

/** Epoch milliseconds for an ISO timestamp, or null when missing/unparseable. */
export function timeMs(iso: string | null | undefined): number | null {
  if (!hasTime(iso)) return null
  return new Date(iso as string).getTime()
}

/** Localized absolute timestamp, or "never" when missing/zero, or the raw input when unparseable. */
export function stampOf(iso: string | null | undefined): string {
  if (!iso || iso.startsWith('0001-01-01')) return 'never'
  const t = new Date(iso)
  if (Number.isNaN(t.getTime())) return iso
  return t.toLocaleString()
}

/**
 * The one client-side pluralization rule: "3 operators", "1 operator", with an
 * optional detail a screen appends after a middot ("3 secrets · 1 from env").
 * Every count line that names an entity imports this, so no screen writes its own
 * `${n} ${noun}${n === 1 ? '' : 's'}`.
 */
export function countLabel(count: number, noun: string, detail = ''): string {
  const head = `${count} ${noun}${count === 1 ? '' : 's'}`
  return detail ? `${head} · ${detail}` : head
}

/** Relative "time ago" label ("just now", "3m ago", "2h ago", "5d ago", then a date). */
export function relTimeOf(iso: string | null | undefined): string {
  if (!hasTime(iso)) return 'never'
  const t = new Date(iso as string)
  const ms = Date.now() - t.getTime()
  const mins = Math.floor(ms / 60000)
  if (mins < 1) return 'just now'
  if (mins < 60) return `${mins}m ago`
  const hours = Math.floor(mins / 60)
  if (hours < 24) return `${hours}h ago`
  const days = Math.floor(hours / 24)
  if (days < 30) return `${days}d ago`
  return t.toLocaleDateString()
}
