// The shared page shell for the registry list screens.
//
// One component owns the six blocks the operators, providers and secrets screens
// used to build by hand: the head (title, count line and the add button), the
// screen's note, the error banner, the create card, the loading/empty line, and
// the wrapper the blocks lay out in. A screen supplies only its noun, its count,
// its note, its empty label and its list content — never its own `creating`
// state, and never one of the class strings.
//
// The rules the three screens had already drifted across live here, once:
//
//   - a failed load shows the error banner and never the loading line;
//   - a load that has not returned yet shows the loading line, and a load that
//     returned nothing shows the screen's empty label;
//   - the count line reads "loading…" while there is no count, and the
//     pluralization rule in lib/format.ts owns every count it does show.
import { useCallback, useState, type ReactNode } from 'react'
import { countLabel } from '../lib/format'
import {
  addBtnCls,
  bodyCls,
  createCardCls,
  errorCls,
  headCls,
  noteCls,
  stateCls,
  subCls,
  titleCls,
} from './registryClasses'

/** What the create card can do to itself, handed to `renderForm`. */
export interface RegistryFormControls {
  /** Hide the create card, without saving. */
  cancel: () => void
  /** Hide the create card and tell the screen its data changed. */
  saved: () => void
}

export interface RegistryPageProps {
  /** The screen's title, in the page head. */
  title: string
  /** The singular noun the count line pluralizes: "operator" reads "3 operators". */
  noun: string
  /** How many entities the screen holds, or null while nothing has loaded. */
  count: number | null
  /** A screen's own detail, appended to the count line ("1 from env · 2 manual"). */
  countDetail?: string
  /** The message of the screen's last failure, or null. */
  error: string | null
  /** What the state line reads when the load returned nothing. */
  emptyLabel: string
  /** A screen-only explanatory note, rendered in a dashed box above the list. */
  note?: ReactNode
  /** Called when the create card's save settles, so the screen can refetch. */
  onSaved: () => void
  /** Builds the create card's body from the card's controls. */
  renderForm: (controls: RegistryFormControls) => ReactNode
  /** The screen's list content: a grid, a list, anything that fills the page. */
  children: ReactNode
}

/**
 * RegistryPage — the page shell every registry list screen renders. The screen
 * keeps its own loader, its poll interval and its data shape; the shell owns the
 * layout, the create state and the one order the states appear in.
 */
export function RegistryPage({
  title,
  noun,
  count,
  countDetail,
  error,
  emptyLabel,
  note,
  onSaved,
  renderForm,
  children,
}: RegistryPageProps) {
  // The create state, owned here: no screen declares one, and the card hides itself
  // on save or cancel.
  const [creating, setCreating] = useState(false)

  const cancel = useCallback(() => setCreating(false), [])
  const saved = useCallback(() => {
    setCreating(false)
    onSaved()
  }, [onSaved])

  // The opening line of the count sub-line: what the count reads before there is
  // one. It is the same on every screen, error or not.
  const countText = count === null ? 'loading…' : countLabel(count, noun, countDetail)

  // The state line, in one order: the error banner replaces it entirely, and the
  // create card replaces it while it is open.
  const stateLine = error !== null ? null : count === null ? `loading ${noun}…` : count === 0 ? emptyLabel : null

  return (
    <main className="content">
      {/* Page header: title, count and the add button live on one wrapping row, so
          the header reflows instead of pushing the page into horizontal scroll at
          narrow viewports. */}
      <header className={headCls}>
        <h1 className={titleCls}>{title}</h1>
        <span className={subCls}>{countText}</span>
        <button type="button" className={addBtnCls} onClick={() => setCreating(true)}>
          {`+ Add ${noun}`}
        </button>
      </header>
      {note && <div className={noteCls}>{note}</div>}
      <div className={bodyCls}>
        {error && (
          <div className={errorCls} role="alert">
            {error}
          </div>
        )}
        {creating && <section className={createCardCls}>{renderForm({ cancel, saved })}</section>}
        {stateLine && <div className={stateCls}>{stateLine}</div>}
        {count !== null && count > 0 && children}
      </div>
    </main>
  )
}
