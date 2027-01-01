import { useEffect, useState } from 'react'
import { api, type Provider } from '../lib/api'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { RegistryPage } from '../components/RegistryPage'
import { OperatorsGrid } from '../components/OperatorsGrid'
import { OperatorForm } from '../components/OperatorForm'
import { navigate } from '../lib/router'

/** Operators — every operator on one page, editable in place.
 *  The page skeleton is the shared RegistryPage, which owns the head, the error
 *  banner, the create card and the state line; this screen supplies the provider
 *  list the form needs, the noun and the count, and the grid itself. */
export function Operators() {
  const [providers, setProviders] = useState<Provider[]>([])
  const { data: operators, error, reload: loadOperators } = usePollingResource(
    () => api.operators(),
    POLL_INTERVALS.normal,
  )

  useEffect(() => {
    api
      .providers()
      .then(setProviders)
      .catch(() => setProviders([]))
  }, [])

  return (
    <RegistryPage
      title="Operators"
      noun="operator"
      count={operators?.length ?? null}
      countDetail="effective config"
      error={error}
      emptyLabel="no operators configured"
      onSaved={loadOperators}
      renderForm={({ cancel, saved }) => (
        <OperatorForm providers={providers} onSaved={saved} onCancel={cancel} />
      )}
    >
      <OperatorsGrid
        operators={operators ?? []}
        onOpen={(id) => navigate(`/operators/${encodeURIComponent(id)}`)}
      />
    </RegistryPage>
  )
}
