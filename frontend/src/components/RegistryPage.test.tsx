// Regression tests for the shared page shell. The three rules the registry screens
// used to drift across live here once, so they are checked here once: a failed
// load shows the error banner and never the loading line, the create card owns its
// own state, and the count line reads the same on every screen.
import { afterEach, describe, expect, it } from 'vitest'
import { act, createElement } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { RegistryPage, type RegistryFormControls, type RegistryPageProps } from './RegistryPage'

// React 19 requires the act environment flag before `act` may run.
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

const LIST = 'the list'

const roots: Array<{ root: Root; host: HTMLElement }> = []

/** Mount the shell into a detached host and hand back the text it rendered and
 *  the buttons it can click. */
function mount(props: Partial<RegistryPageProps>): { text: () => string; click: (label: string) => void } {
  const host = document.createElement('div')
  document.body.appendChild(host)
  const root = createRoot(host)
  roots.push({ root, host })
  const full: RegistryPageProps = {
    title: 'Operators',
    noun: 'operator',
    count: null,
    error: null,
    emptyLabel: 'no operators configured',
    onSaved: () => undefined,
    renderForm: () => null,
    ...props,
    children: LIST,
  }
  act(() => {
    root.render(createElement(RegistryPage, full))
  })
  return {
    text: () => host.textContent ?? '',
    click: (label: string) => {
      const button = [...host.querySelectorAll('button')].find((b) => b.textContent === label)
      if (!button) throw new Error(`no button labelled ${label}`)
      act(() => {
        button.click()
      })
    },
  }
}

/** A stand-in for the screens' forms: two buttons wired to the card's controls. */
function fakeForm(controls: RegistryFormControls) {
  return createElement(
    'div',
    null,
    createElement('button', { key: 'cancel', onClick: controls.cancel }, 'Cancel'),
    createElement('button', { key: 'save', onClick: controls.saved }, 'Save'),
  )
}

afterEach(() => {
  while (roots.length > 0) {
    const { root, host } = roots.pop()!
    act(() => {
      root.unmount()
    })
    host.remove()
  }
})

describe('RegistryPage', () => {
  it('renders the head, the count line and the add button', () => {
    const screen = mount({ count: 3 })
    expect(screen.text()).toContain('Operators')
    expect(screen.text()).toContain('3 operators')
    expect(screen.text()).toContain('+ Add operator')
  })

  it('the count line reads the same on every screen while nothing has loaded', () => {
    const screen = mount({ count: null })
    expect(screen.text()).toContain('loading…')
    // The state line names the screen's own noun.
    expect(screen.text()).toContain('loading operator…')
  })

  it('a failed load shows the error banner and never the loading line', () => {
    const screen = mount({ count: null, error: 'boom' })
    expect(screen.text()).toContain('boom')
    expect(screen.text()).not.toContain('loading operator…')
    expect(screen.text()).not.toContain('no operators configured')
  })

  it('an empty load shows the screen empty label, and a loaded one shows its list', () => {
    const empty = mount({ count: 0 })
    expect(empty.text()).toContain('no operators configured')
    expect(empty.text()).not.toContain(LIST)

    const loaded = mount({ count: 2 })
    expect(loaded.text()).toContain('2 operators')
    expect(loaded.text()).not.toContain('no operators configured')
  })

  it('appends the screen detail to the count line', () => {
    const screen = mount({ count: 2, countDetail: '1 from env · 1 manual' })
    expect(screen.text()).toContain('2 operators · 1 from env · 1 manual')
  })

  it('renders the screen note above the list, and only when the screen has one', () => {
    const withNote = mount({ count: 0, note: 'Seeded at boot' })
    expect(withNote.text()).toContain('Seeded at boot')

    const withoutNote = mount({ count: 0 })
    expect(withoutNote.text()).not.toContain('Seeded at boot')
  })

  it('the create card hides on cancel, and reports a save to the screen', () => {
    const saved: string[] = []
    const screen = mount({
      count: 0,
      onSaved: () => saved.push('saved'),
      renderForm: fakeForm,
    })
    expect(screen.text()).not.toContain('Cancel')

    // The add button opens the card; nothing else on the page is a control.
    screen.click('+ Add operator')
    expect(screen.text()).toContain('Cancel')

    screen.click('Cancel')
    expect(screen.text()).not.toContain('Cancel')
    expect(saved).toEqual([])
    // The state line comes back once the card is closed.
    expect(screen.text()).toContain('no operators configured')

    screen.click('+ Add operator')
    screen.click('Save')
    expect(saved).toEqual(['saved'])
    expect(screen.text()).not.toContain('Save')
  })
})
