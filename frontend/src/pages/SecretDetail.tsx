import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import { errMessage } from '../lib/errors'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { secretBadge, secretStatLabels, secretStatValue } from '../lib/secrets'
import { countLabel, stampOf } from '../lib/format'
import { navigate } from '../lib/router'
import { SecretForm } from '../components/SecretForm'
import { Badge } from '../components/Badge'
import {
  DetailPage,
  DetailHead,
  DetailLayout,
  DetailFact,
  DetailSection,
  DetailEditArea,
  DetailCard,
} from '../components/DetailPage'

export function SecretDetail({ secretName }: { secretName: string }) {
  const [editing, setEditing] = useState(false)
  const [confirmingReset, setConfirmingReset] = useState(false)
  const [resetting, setResetting] = useState(false)

  const { data, error, reload, setError } = usePollingResource(
    async () => {
      const [secrets, operators] = await Promise.all([api.secrets(), api.operators()])
      return { secret: secrets.find((s) => s.name === secretName) ?? null, operators }
    },
    POLL_INTERVALS.slow,
    { deps: [secretName], clearOnError: true },
  )

  const secret = data?.secret ?? null
  const operators = data?.operators ?? []

  useEffect(() => {
    if (!confirmingReset) return
    const t = setTimeout(() => setConfirmingReset(false), 5000)
    return () => clearTimeout(t)
  }, [confirmingReset])

  const referencedBy = operators.filter((a) => a.permissions?.env?.includes(secretName)).map((a) => a.id)

  const reset = async () => {
    setConfirmingReset(false)
    setResetting(true)
    setError(null)
    try {
      await api.deleteSecret(secretName)
      navigate('/secrets')
    } catch (e) {
      setError(errMessage(e))
      setResetting(false)
    }
  }

  const { kind: badgeKind, text: badgeText } = secretBadge(secret)
  const [discBg, discFg] = avatarPalette(secretName)

  return (
    <DetailPage to="/secrets" label="secrets" noun="secret" error={error} loading={!secret}>
      {secret && (
        <DetailCard>
          <DetailHead
            avatar={{ letter: avatarLetter(secret.name), color: discBg, fg: discFg }}
            kicker="Secret"
            title={secret.name}
            subtitle={`last updated ${stampOf(secret.updated_at)}`}
            actions={
              <div className="flex flex-wrap items-center justify-end gap-2.5">
                {editing ? (
                  <button type="button" className="btn-ghost" onClick={() => setEditing(false)}>
                    Cancel
                  </button>
                ) : (
                  <>
                    <button type="button" className="btn-ghost" onClick={() => setEditing(true)}>
                      {secret.has_manual ? 'Replace' : 'Override'}
                    </button>
                    {secret.has_manual && !confirmingReset && (
                      <button type="button" className="btn-danger" onClick={() => setConfirmingReset(true)} disabled={resetting}>
                        Reset
                      </button>
                    )}
                  </>
                )}
              </div>
            }
            status={<Badge kind={badgeKind}>{badgeText}</Badge>}
          />

          {editing ? (
            <DetailEditArea>
              <SecretForm
                secret={secret}
                onSaved={() => {
                  setEditing(false)
                  reload()
                }}
                onCancel={() => setEditing(false)}
              />
            </DetailEditArea>
          ) : confirmingReset ? (
            <div className="flex flex-col gap-[11px] p-[18px]">
              <p className="m-0 max-w-[560px] text-[13px] leading-[1.55] text-text">
                {secret.has_env
                  ? 'Clear the manual override and fall back to the environment value?'
                  : 'Clear the manual override — this secret will be unset?'}
              </p>
              <div className="flex flex-wrap items-center justify-end gap-2.5 pt-0.5">
                <button type="button" className="btn-ghost" onClick={() => setConfirmingReset(false)} disabled={resetting}>
                  Cancel
                </button>
                <button type="button" className="btn-danger" onClick={reset} disabled={resetting}>
                  {resetting ? '…' : 'Confirm reset'}
                </button>
              </div>
            </div>
          ) : (
            <DetailLayout
              facts={
                <>
                  <DetailFact label="Source">{badgeText}</DetailFact>
                  <DetailFact label={secretStatLabels.fromEnv} mono>
                    {secretStatValue(secret, 'fromEnv')}
                  </DetailFact>
                  <DetailFact label={secretStatLabels.manual} mono>
                    {secretStatValue(secret, 'manual')}
                  </DetailFact>
                  <DetailFact label="Last updated">{stampOf(secret.updated_at)}</DetailFact>
                </>
              }
            >
              <DetailSection title="Referenced by" count={countLabel(referencedBy.length, 'operator')}>
                {referencedBy.length > 0 ? (
                  referencedBy.map((id) => (
                    <span
                      key={id}
                      className="max-w-full break-words rounded-full border border-line bg-panel-2 px-3 py-[5px] text-center font-mono text-[11px] font-semibold text-bright"
                    >
                      {id}
                    </span>
                  ))
                ) : (
                  <span className="rounded-lg border border-[rgba(108,169,168,0.3)] bg-[rgba(108,169,168,0.12)] px-2.5 py-1 font-mono text-[10px] font-semibold text-accent-2">
                    —
                  </span>
                )}
              </DetailSection>

              <DetailSection title="Notes" variant="block" last>
                <div className="whitespace-pre-wrap break-words font-sans text-[11.5px] leading-[1.7] text-text">
                  Environment values are seeded once at boot. A manual value overrides the environment — pick
                  Override to set one, Reset to fall back. Values are never displayed or returned by the API.
                  Operators see this secret only if they declare it in permissions.env — the key env var of
                  their provider is always passed through.
                </div>
              </DetailSection>
            </DetailLayout>
          )}
        </DetailCard>
      )}
    </DetailPage>
  )
}