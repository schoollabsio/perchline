import { useEffect, useRef, useState } from 'react'
import { clearAPIToken, getAPIToken, setAPIToken } from '../lib/apitoken'
import { trapTabKey } from '../lib/focus'

interface Props {
  open: boolean
  onClose(): void
  /** Called after the token changes, so a screen can refetch with the new one. */
  onSaved(): void
}

/**
 * The API token dialog — the one place an operator supplies the shared credential.
 *
 * The token is held in memory for the session only (see lib/apitoken.ts): it never
 * goes into localStorage, the SQLite store, or the YAML config, and a reload
 * clears it. That is deliberate — a credential should not outlive the session that
 * typed it.
 *
 * The input is a password field, so the value is not left on screen or in the
 * browser's autocomplete history for the next person on a shared machine.
 */
export function TokenDialog({ open, onClose, onSaved }: Props) {
  const [value, setValue] = useState('')
  const [error, setError] = useState<string | null>(null)
  const inputRef = useRef<HTMLInputElement>(null)
  const dialogRef = useRef<HTMLDivElement>(null)
  const onCloseRef = useRef(onClose)
  onCloseRef.current = onClose

  // Show what is already configured, and reset the form each time the dialog opens.
  useEffect(() => {
    if (!open) return
    let alive = true
    setValue('')
    setError(null)
    // Focus the input on open, and return focus to the trigger on close.
    const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
    const dialog = dialogRef.current
    if (dialog) {
      if (inputRef.current) inputRef.current.focus({ preventScroll: true })
      else dialog.focus({ preventScroll: true })
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (!alive) return
      if (event.key === 'Escape') {
        event.preventDefault()
        onCloseRef.current()
        return
      }
      if (dialog) trapTabKey(dialog, event)
    }
    document.addEventListener('keydown', onKeyDown)
    return () => {
      alive = false
      document.removeEventListener('keydown', onKeyDown)
      if (previousFocus?.isConnected) previousFocus.focus({ preventScroll: true })
    }
  }, [open])

  if (!open) return null

  const configured = getAPIToken() !== ''

  const save = () => {
    const next = value.trim()
    if (!next) {
      setError('An API token is required')
      return
    }
    setAPIToken(next)
    setValue('')
    setError(null)
    onSaved()
  }

  const forget = () => {
    clearAPIToken()
    setValue('')
    setError(null)
    onSaved()
  }

  return (
    <div
      className="fixed inset-0 z-50 flex justify-center overflow-y-auto bg-[rgba(18,24,29,0.66)] p-5 backdrop-blur-[3px]"
      onMouseDown={(e) => e.target === e.currentTarget && onClose()}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-label="API token"
        tabIndex={-1}
        className="my-auto flex w-full max-w-[460px] flex-col gap-2.5 rounded-[10px] border border-line bg-panel px-5 pt-5 pb-4 shadow-[0_24px_60px_rgba(0,0,0,0.45)]"
      >
        <div className="mb-0.5 flex items-start justify-between gap-3">
          <div className="flex flex-col gap-1">
            <div className="font-mono text-[9.5px] font-bold uppercase tracking-[0.2em] text-accent">API token</div>
            <div className="mt-0.5 font-display text-[19px] font-medium tracking-[0.01em] text-bright">
              Supply the API token
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close dialog"
            className="h-[30px] w-[30px] shrink-0 cursor-pointer rounded-md border border-line-2 bg-transparent text-[17px] leading-none text-dim transition-colors hover:bg-panel-2 hover:text-bright"
          >
            ×
          </button>
        </div>

        <p className="font-sans text-[11.5px] leading-[1.55] tracking-[0.02em] text-dim">
          Every request to the API carries this token as <code className="font-mono">Authorization: Bearer</code>. It is
          held in memory for this session only — never in the SQLite store, the YAML config, or a file — and a reload
          clears it.
        </p>

        <label htmlFor="dialog-token" className="font-mono text-[9.5px] font-bold uppercase tracking-[0.14em] text-dim">
          Token
        </label>
        <input
          id="dialog-token"
          ref={inputRef}
          type="password"
          autoComplete="off"
          spellCheck={false}
          placeholder={configured ? 'replace the configured token' : 'paste the token from your data dir'}
          value={value}
          onChange={(e) => setValue(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault()
              save()
            }
          }}
          className="h-[38px] w-full rounded-md border border-line bg-bg-2 px-2.5 font-mono text-[12.5px] text-bright outline-none transition-[border-color,box-shadow] focus:border-accent focus:shadow-[0_0_0_3px_rgba(178,237,223,0.14)] placeholder:font-sans placeholder:tracking-normal placeholder:text-dim"
        />

        {configured ? (
          <div className="font-mono text-[10.5px] tracking-[0.03em] text-dim">
            A token is configured for this session.
          </div>
        ) : null}

        {error ? <div className="font-mono text-[10.5px] tracking-[0.03em] text-err">{error}</div> : null}

        <div className="flex items-center justify-end gap-2.5 pt-1">
          {configured ? (
            <button type="button" className="btn-ghost" onClick={forget}>
              Forget
            </button>
          ) : null}
          <button type="button" className="btn-ghost" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="btn-primary" onClick={save} disabled={!value.trim()}>
            Save
          </button>
        </div>
      </div>
    </div>
  )
}