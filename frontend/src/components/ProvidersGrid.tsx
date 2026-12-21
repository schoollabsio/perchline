import type { Provider } from '../lib/api'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { Avatar } from './library/Avatar'
import { Card } from './library/Card'

export function ProvidersGrid({
  providers,
  onOpen,
}: {
  providers: Provider[]
  onOpen?: (name: string) => void
}) {
  return (
    <div className="ag-grid">
      {providers.map((p) => {
        const [bg, fg] = avatarPalette(p.name)
        const inUse = p.in_use_by?.length ?? 0
        return (
          <Card
            key={p.name}
            className="ag-grid-card"
            onClick={() => onOpen?.(p.name)}
          >
            <div className="ag-card-head">
              <Avatar letter={avatarLetter(p.name)} color={bg} fg={fg} size="lg" />
              <span className="ag-card-titlewrap">
                <span className="ag-name">{p.name}</span>
                <span className="ag-idline">{p.api}</span>
              </span>
              {inUse > 0 && <span className="ag-status">in use · {inUse}</span>}
            </div>
            <div className="ag-stats">
              <div className="ag-stat">
                <span className="ag-stat-k">Models</span>
                <span className="ag-stat-v">{p.models.length}</span>
              </div>
              <div className="ag-stat">
                <span className="ag-stat-k">Key env</span>
                <span className="ag-stat-v mono">{p.api_key_env || '—'}</span>
              </div>
              <div className="ag-stat">
                <span className="ag-stat-k">Auth</span>
                <span className="ag-stat-v">{p.auth_header ? 'Bearer header' : 'body field'}</span>
              </div>
              <div className="ag-stat">
                <span className="ag-stat-k">Base URL</span>
                <span className="ag-stat-v" title={p.base_url}>
                  {p.base_url ?? '—'}
                </span>
              </div>
            </div>
          </Card>
        )
      })}
    </div>
  )
}
