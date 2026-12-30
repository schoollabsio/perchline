import { api } from '../lib/api'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { RegistryPage } from '../components/RegistryPage'
import { ProvidersGrid } from '../components/ProvidersGrid'
import { ProviderForm } from '../components/ProviderForm'
import { navigate } from '../lib/router'
import { BUILTIN_PROVIDERS } from '../lib/providers'

/** Providers — the shared custom-provider registry as a clickable grid. The page
 *  shell (header, count line, error/loading/empty states, create card) is shared;
 *  this screen keeps only its loader, its form and its grid. */
export function Providers() {
  const { data: providers, error, reload } = usePollingResource(() => api.providers(), POLL_INTERVALS.normal)

  return (
    <RegistryPage
      title="Providers"
      noun="provider"
      countNoun="custom provider"
      count={providers?.length ?? null}
      error={error}
      emptyLabel={
        <>
          No custom providers — operators reference built-ins ({BUILTIN_PROVIDERS.join(', ')}) or models whose
          provider is inferred.
        </>
      }
      onSaved={reload}
      renderForm={(actions) => <ProviderForm onSaved={actions.saved} onCancel={actions.cancel} />}
    >
      {providers && providers.length > 0 && (
        <ProvidersGrid providers={providers} onOpen={(name) => navigate(`/providers/${encodeURIComponent(name)}`)} />
      )}
    </RegistryPage>
  )
}