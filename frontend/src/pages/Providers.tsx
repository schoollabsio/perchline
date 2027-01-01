import { api } from '../lib/api'
import { BUILTIN_PROVIDERS } from '../lib/providers'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { RegistryPage } from '../components/RegistryPage'
import { ProvidersGrid } from '../components/ProvidersGrid'
import { ProviderForm } from '../components/ProviderForm'
import { navigate } from '../lib/router'

/** Providers — the shared custom-provider registry as a clickable grid.
 *  The page skeleton is the shared RegistryPage, which owns the head, the error
 *  banner, the create card and the state line; this screen supplies the noun and
 *  the count, and the grid itself. */
export function Providers() {
  const { data: providers, error, reload } = usePollingResource(() => api.providers(), POLL_INTERVALS.normal)

  return (
    <RegistryPage
      title="Providers"
      noun="provider"
      count={providers?.length ?? null}
      error={error}
      emptyLabel={`No custom providers — operators reference built-ins (${BUILTIN_PROVIDERS.join(
        ', ',
      )}) or models whose provider is inferred.`}
      onSaved={reload}
      renderForm={({ cancel, saved }) => <ProviderForm onSaved={saved} onCancel={cancel} />}
    >
      <ProvidersGrid providers={providers ?? []} onOpen={(name) => navigate(`/providers/${encodeURIComponent(name)}`)} />
    </RegistryPage>
  )
}
