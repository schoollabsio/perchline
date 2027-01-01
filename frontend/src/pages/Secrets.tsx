import { useCallback } from 'react'
import { api } from '../lib/api'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { RegistryPage } from '../components/RegistryPage'
import { SecretsList } from '../components/SecretsList'
import { SecretForm } from '../components/SecretForm'
import { navigate } from '../lib/router'

/** Secrets — env-seeded secrets plus manual overrides. Values are never
 *  displayed; only presence and last-touch state.
 *  The page skeleton is the shared RegistryPage, which owns the head, the error
 *  banner, the create card and the state line; this screen supplies the note, the
 *  count, and the list itself. */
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
      countDetail={`${envCount} from env · ${manualCount} manual`}
      error={error}
      emptyLabel="no secrets configured"
      onSaved={reload}
      note={
        <>
          Environment values are seeded once at boot and used by operators by default. A manual value overrides the
          environment — pick <strong className="font-bold text-warm">Override</strong> to set one,{' '}
          <strong className="font-bold text-warm">Reset</strong> to fall back. Values are never displayed or returned
          by the API.
        </>
      }
      renderForm={({ cancel, saved }) => <SecretForm onSaved={saved} onCancel={cancel} />}
    >
      <SecretsList
        secrets={secrets ?? []}
        referencedBy={referencedBy}
        onOpen={(name) => navigate(`/secrets/${encodeURIComponent(name)}`)}
        onChanged={reload}
      />
    </RegistryPage>
  )
}
