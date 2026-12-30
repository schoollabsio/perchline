// Shared secret vocabulary.
//
// The "status to badge" mapping (status string to BadgeKind plus label text), the
// "From env" / "Manual" stat labels, and the "which operators reference this secret"
// rule live here once, so every view renders the same kind, wording and membership
// for the same secret.
import type { Secret } from './api'
import type { BadgeKind } from '../components/Badge'

export type SecretStatus = 'manual' | 'env' | 'unset'

/** Fields needed to compute a secret's presence status. */
export type SecretPresence = Pick<Secret, 'has_env' | 'has_manual'>

/** Fields needed to ask whether an operator references a secret by name. */
export type SecretReferrer = { id: string; permissions?: { env?: string[] } }

const TEXT_BY_STATUS: Record<SecretStatus, string> = {
  manual: 'manual override',
  env: 'from env',
  unset: 'not set',
}

const KIND_BY_STATUS: Record<SecretStatus, BadgeKind> = {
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
  kind: BadgeKind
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

/**
 * The operators that reference a secret, by id: the ones whose `permissions.env`
 * name it. An operator that declares no env list, or one that does not name this
 * secret, is not a referrer.
 */
export function secretReferencedBy(operators: SecretReferrer[] | null | undefined, name: string): string[] {
  return (operators ?? []).filter((a) => a.permissions?.env?.includes(name)).map((a) => a.id)
}
