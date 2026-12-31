import { afterEach, describe, expect, it } from 'vitest'
import { act, createElement } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import type { OperatorView } from '../lib/api'
import { LineRoster } from './LineRoster'

// React 19 requires the act environment flag before `act` may run.
;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

const operators: OperatorView[] = [
  { id: 'writer', name: 'Writer' },
  { id: 'reviewer', name: 'Reviewer' },
  { id: 'publisher', name: 'Publisher' },
  { id: 'editor', name: 'Editor' },
  { id: 'approver', name: 'Approver' },
]

const roots: Root[] = []

function renderRoster(operatorIds: string[], preview = false, emptyLabel?: string): HTMLElement {
  const host = document.createElement('div')
  const root = createRoot(host)
  roots.push(root)
  act(() => {
    root.render(createElement(LineRoster, { operatorIds, operators, preview, emptyLabel }))
  })
  return host
}

afterEach(() => {
  while (roots.length > 0) {
    const root = roots.pop()!
    act(() => root.unmount())
  }
})

describe('LineRoster', () => {
  it('limits card previews and reports the remaining operators', () => {
    const host = renderRoster(operators.map((operator) => operator.id), true)

    expect(host.querySelectorAll('button')).toHaveLength(3)
    expect(host.textContent).toContain('Writer')
    expect(host.textContent).toContain('Reviewer')
    expect(host.textContent).toContain('Publisher')
    expect(host.textContent).not.toContain('Editor')
    expect(host.textContent).toContain('+2 more')
  })

  it('shows the complete roster in the detail view', () => {
    const host = renderRoster(operators.map((operator) => operator.id))

    expect(host.querySelectorAll('button')).toHaveLength(operators.length)
    expect(host.textContent).toContain('Editor (editor)')
    expect(host.textContent).toContain('Approver (approver)')
    expect(host.textContent).not.toContain('+2 more')
  })

  it('uses the supplied empty-membership message', () => {
    const host = renderRoster([], false, 'No operators — membership is optional.')

    expect(host.textContent).toBe('No operators — membership is optional.')
    expect(host.querySelectorAll('button')).toHaveLength(0)
  })
})
