const FOCUSABLE_SELECTOR = [
  'a[href]',
  'button:not([disabled])',
  'input:not([disabled]):not([type="hidden"])',
  'select:not([disabled])',
  'textarea:not([disabled])',
  '[contenteditable="true"]',
  '[tabindex]:not([tabindex="-1"])',
].join(',')

/** Return the controls that can currently receive keyboard focus in a container. */
export function focusableElements(container: HTMLElement): HTMLElement[] {
  return Array.from(container.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR)).filter(
    (element) =>
      element.tabIndex >= 0 &&
      !element.closest('[inert]') &&
      element.getClientRects().length > 0,
  )
}

/** Focus the first control, or the container itself when it has no controls. */
export function focusFirst(container: HTMLElement): void {
  const target = focusableElements(container)[0] ?? container
  target.focus({ preventScroll: true })
}

/** Keep Tab and Shift+Tab within a modal container. */
export function trapTabKey(container: HTMLElement, event: KeyboardEvent): void {
  if (event.key !== 'Tab') return

  const controls = focusableElements(container)
  if (controls.length === 0) {
    event.preventDefault()
    container.focus({ preventScroll: true })
    return
  }

  const first = controls[0]
  const last = controls[controls.length - 1]
  const active = document.activeElement
  const outside = active === container || !container.contains(active)

  if (event.shiftKey && (active === first || outside)) {
    event.preventDefault()
    last.focus({ preventScroll: true })
  } else if (!event.shiftKey && (active === last || outside)) {
    event.preventDefault()
    first.focus({ preventScroll: true })
  }
}
