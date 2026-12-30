import { useCallback } from 'react'
import { api } from '../lib/api'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { secretStatLabels } from '../lib/secrets'
import { RegistryPage } from '../components/RegistryPage'
import { SecretsList } from '../components/SecretsList'
import { SecretForm } from '../components/SecretForm'
import { navigate } from '../lib/router'

/** Secrets — env-seeded secrets plus manual overrides. Values are never
 *  displayed; only presence and last-touch state. The page shell (header, count
 *  line, error/loading/empty states, create card) is shared; this screen keeps
 *  only its loader, its form, its note and its list. */
export function Secrets() {
  const { data, error, reload } = usePollingResource(
    async () => {
      const [secrets, operators] = await Promise.all([api.secrets(), api.operators()])
      return { secrets, operators }
    },
    POLL_INTERVALS.slow,
  )

  const secrets = data?.secrets ?? null
  const operators = data?.operators ?? []

  const referencedBy = useCallback(
    (name: string): string[] => {
      const out: string[] = []
      for (const a of operators) {
        if (a.permissions?.env?.includes(name)) out.push(a.id)
      }
      return out
    },
    [operators],
  )

  const envCount = secrets?.filter((s) => s.has_env).length ?? 0
  const manualCount = secrets?.filter((s) => s.has_manual).length ?? 0

  return (
    <RegistryPage
      title="Secrets"
      noun="secret"
      count={secrets?.length ?? null}
      countSuffix={
        secrets
          ? `${envCount} ${secretStatLabels.fromEnv} · ${manualCount} ${secretStatLabels.manual}`
          : undefined
      }
      error={error}
      emptyLabel="no secrets configured"
      note={
        <>
          Environment values are seeded once at boot and used by operators by default. A manual value overrides the
          environment — pick <strong className="font-bold text-warm">Override</strong> to set one,{' '}
          <strong className="font-bold text-warm">Reset</strong> to fall back. Values are never displayed or returned
          by the API.
        </>
      }
      onSaved={reload}
      renderForm={(actions) => <SecretForm onSaved={actions.saved} onCancel={actions.cancel} />}
    >
      {secrets && secrets.length > 0 && (
        <SecretsList
          secrets={secrets}
          referencedBy={referencedBy}
          onOpen={(name) => navigate(`/secrets/${encodeURIComponent(name)}`)}
          onChanged={reload}
        />
      )}
    </RegistryPage>
  )
}