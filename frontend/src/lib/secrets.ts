// Shared secret vocabulary.
//
// The "status to badge" mapping (status string to BadgeKind plus label text),
// the "From env" / "Manual" stat labels and the "who declares this secret"
// rule live here once, so every view renders the same kind, wording and
// reference count for the same secret.
import type { OperatorView, Secret } from './api'
import type { BadgeKind } from '../components/Badge'

export type SecretStatus = 'manual' | 'env' | 'unset'

/** Fields needed to compute a secret's presence status. */
export type SecretPresence = Pick<Secret, 'has_env' | 'has_manual'>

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

/** Fields needed to answer "which operators declare this secret". */
export type SecretReferrer = Pick<OperatorView, 'id' | 'permissions'>

/**
 * The "who references this secret" rule: an operator sees a secret only when it
 * declares it in `permissions.env`. Defined once here, so the list page and the
 * detail page cannot drift into counting different operators for the same secret.
 */
export function operatorsReferencingSecret(
  operators: SecretReferrer[] | null | undefined,
  name: string,
): string[] {
  const out: string[] = []
  for (const operator of operators ?? []) {
    if (operator.permissions?.env?.includes(name)) out.push(operator.id)
  }
  return out
}

/** Canonical yes/no value for a stat row (a stat row only reads the flag it
 * names, so a missing secret is always 'no'). */
export function secretStatValue(secret: SecretPresence | null | undefined, key: SecretStatKey): string {
  return secret && secret[key === 'fromEnv' ? 'has_env' : 'has_manual'] ? 'yes' : 'no'
}