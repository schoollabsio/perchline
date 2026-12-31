// Shared secret status vocabulary.
//
// The "status to badge" mapping (status string to a kind plus label text) and the
// "From env" / "Manual" stat labels live here once, so every view renders the
// same kind and wording for the same secret. The kind vocabulary itself is owned
// by lib/runStatus.ts, shared with the screens that render a run's status.
import type { Secret } from './api'
import type { RunStatusKind } from './runStatus'

export type SecretStatus = 'manual' | 'env' | 'unset'

/** Fields needed to compute a secret's presence status. */
export type SecretPresence = Pick<Secret, 'has_env' | 'has_manual'>

const TEXT_BY_STATUS: Record<SecretStatus, string> = {
  manual: 'manual override',
  env: 'from env',
  unset: 'not set',
}

const KIND_BY_STATUS: Record<SecretStatus, RunStatusKind> = {
  manual: 'idle',
  env: 'run',
  unset: 'off',
}

/** Derive the status of a secret from its presence flags. A null/missing
 * secret counts as unset. */
export function secretStatus(secret: SecretPresence | null | undefined): SecretStatus {
  if (!secret) return 'unset'
  if (secret.has_manual) return 'manual'
  if (secret.has_env) return 'env'
  return 'unset'
}

/** The canonical status to badge kind + label text mapping. */
export function secretBadge(secret: SecretPresence | null | undefined): {
  status: SecretStatus
  kind: RunStatusKind
  text: string
} {
  const status = secretStatus(secret)
  return { status, kind: KIND_BY_STATUS[status], text: TEXT_BY_STATUS[status] }
}

export type SecretStatKey = 'fromEnv' | 'manual'

/** Canonical labels for the "From env" / "Manual" stat rows. */
export const secretStatLabels: Record<SecretStatKey, string> = {
  fromEnv: 'From env',
  manual: 'Manual',
}

/** Canonical yes/no value for a stat row (a stat row only reads the flag it
 * names, so a missing secret is always 'no'). */
export function secretStatValue(secret: SecretPresence | null | undefined, key: SecretStatKey): string {
  return secret && secret[key === 'fromEnv' ? 'has_env' : 'has_manual'] ? 'yes' : 'no'
}