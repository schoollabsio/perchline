import { useEffect, useState } from 'react'
import { api, type Provider } from '../lib/api'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { RegistryPage } from '../components/RegistryPage'
import { OperatorsGrid } from '../components/OperatorsGrid'
import { OperatorForm } from '../components/OperatorForm'
import { navigate } from '../lib/router'

/** Operators — every operator on one page, editable in place. The page shell
 *  (header, count line, error/loading/empty states, create card) is shared; this
 *  screen keeps only its loader, its form and its grid. */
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
      countSuffix="effective config"
      error={error}
      emptyLabel="no operators configured"
      onSaved={loadOperators}
      renderForm={(actions) => (
        <OperatorForm providers={providers} onSaved={actions.saved} onCancel={actions.cancel} />
      )}
    >
      {operators && operators.length > 0 && (
        <OperatorsGrid operators={operators} onOpen={(id) => navigate(`/operators/${encodeURIComponent(id)}`)} />
      )}
    </RegistryPage>
  )
}