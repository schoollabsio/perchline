// The shared page shell for the registry list screens.
//
// One component owns the wrapper, the header row (title, count line and the
// "+ Add" button), the explanatory note slot, the error banner, the loading and
// empty lines, the create card and the create state, so the operators, providers
// and secrets screens only declare their noun, their data and their list content
// — the same convention CardGrid follows for the card grid. The screens keep
// their loaders, poll intervals and data shapes: the component abstracts layout,
// not fetching.
import { useState, type ReactNode } from 'react'
import { pluralize } from '../lib/format'
import {
  addBtnCls,
  createCardCls,
  errorCls,
  headCls,
  noteCls,
  stateCls,
  subCls,
  titleCls,
  wrapperCls,
} from './registryClasses'

/** The actions a screen's form gets from the shell: hide the create card and
 *  (on save) refetch the list. */
export interface RegistryFormActions {
  /** Hide the create card and run the screen's onSaved (a reload). */
  saved: () => void
  /** Hide the create card without refetching. */
  cancel: () => void
}

export interface RegistryPageProps {
  /** Page title, shown in the header row. */
  title: string
  /** Singular noun for the "+ Add" button and the loading line, e.g. "operator". */
  noun: string
  /** Items on the screen, or null while the screen is loading. */
  count: number | null
  /** Noun the count line counts in, e.g. "custom provider"; defaults to `noun`. */
  countNoun?: string
  /** Extra text appended to the count line, e.g. "2 From env · 1 Manual". */
  countSuffix?: ReactNode
  /** The last failure, or null. One state order on every screen: a failed load
   *  shows the error banner and never the loading line. */
  error: string | null
  /** Line shown when the list is empty, e.g. "no operators configured". */
  emptyLabel: ReactNode
  /** Screen-specific content shown under the header (the Secrets screen's note). */
  note?: ReactNode
  /** Refetch the list after a successful save. */
  onSaved: () => void
  /** The screen's form, rendered inside the create card while the card is open. */
  renderForm: (actions: RegistryFormActions) => ReactNode
  /** The screen's list content, rendered below the create card. */
  children?: ReactNode
}

/**
 * RegistryPage — the page shell the operators, providers and secrets screens
 * share. The class strings and the pluralization rule live in shared modules
 * (registryClasses, lib/format), so a fourth copy cannot appear.
 */
export function RegistryPage({
  title,
  noun,
  count,
  countNoun,
  countSuffix,
  error,
  emptyLabel,
  note,
  onSaved,
  renderForm,
  children,
}: RegistryPageProps) {
  const [creating, setCreating] = useState(false)
  const counted = countNoun ?? noun

  return (
    <main className="content">
      <div className={wrapperCls}>
        {/* Page header: title, count and the add button live on one wrapping row, so
            the header reflows instead of pushing the page into horizontal scroll at
            narrow viewports. */}
        <header className={headCls}>
          <h1 className={titleCls}>{title}</h1>
          <span className={subCls}>
            {count === null
              ? 'loading…'
              : `${count} ${pluralize(counted, count)}${countSuffix != null ? ` · ${countSuffix}` : ''}`}
          </span>
          <button type="button" className={addBtnCls} onClick={() => setCreating(true)}>
            + Add {noun.toLowerCase()}
          </button>
        </header>
        {note != null && <div className={noteCls}>{note}</div>}
        {error && (
          <div className={errorCls} role="alert">
            {error}
          </div>
        )}
        {count === null && !error && <div className={stateCls}>loading {pluralize(noun, 0).toLowerCase()}…</div>}
        {count === 0 && !creating && <div className={stateCls}>{emptyLabel}</div>}
        {creating && (
          <section className={createCardCls}>
            {renderForm({
              saved: () => {
                setCreating(false)
                onSaved()
              },
              cancel: () => setCreating(false),
            })}
          </section>
        )}
        {children}
      </div>
    </main>
  )
}