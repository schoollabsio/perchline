import type { ReactNode } from 'react'
import { navigate } from '../lib/router'
import { Avatar } from './library/Avatar'

/* ---- the detail-page skeleton, shared by every entity detail screen ----
 * The four detail screens (operator, provider, secret, run) used to hand-build
 * the same page shape — back link, error banner, loading placeholder, a card
 * frame, a "detail head" banner (avatar, kicker, title, subtitle line), a
 * right-hand actions area, an edit-mode area that swaps the banner body for a
 * form, and a two-column facts/main layout. The copies drifted apart, so the
 * shape now lives here once: a page composes DetailPage, DetailHead, DetailCard,
 * DetailLayout, DetailFact, DetailSection, DetailEditArea and supplies only its
 * own content.
 *
 * The styling is entirely utilities: below md the banner stacks (avatar on top,
 * then the title block, then the controls right-aligned) and the facts column
 * sits above the main sections, so every control fits the viewport at phone
 * widths. From md up the banner is a three-column grid and the layout is the
 * two-column facts/sidebar arrangement. Shared rules (.btn-ghost, .btn-danger,
 * .content, .back-link) are untouched. */

/** The banner face: avatar column, title column, controls column. */
const bannerCls =
  'flex flex-col gap-4 border-b border-line bg-bg-2 px-[22px] py-[18px] md:grid md:grid-cols-[48px_minmax(0,1fr)_auto] md:items-center md:gap-[18px]'

/** The small uppercase eyebrow above the title. */
const kickerCls = 'mb-[5px] font-mono text-[9.5px] font-bold uppercase tracking-[0.18em] text-accent'

/** The title face under the banner kicker. */
const titleCls = 'mb-0.5 break-words font-display text-[22px] font-medium tracking-[0.01em] text-bright'

/** The subtitle line under the title: an id, a base URL, or a last-updated stamp. */
const subtitleCls = 'mt-[5px] break-words font-mono text-[11px] tracking-[0.04em] text-dim'

/** The optional prose line under the subtitle, e.g. an operator description. */
const descriptionCls =
  'mb-0 mt-[9px] max-w-[560px] whitespace-pre-wrap break-words text-[11.5px] leading-[1.55] text-dim'

/** The banner controls column: toggles and buttons on top, status line below. */
const actionsCls = 'flex shrink-0 flex-col items-end gap-2.5'

/** The status line under the controls: a badge, counter, or run status. */
const statusCls =
  'inline-flex items-center gap-1.5 whitespace-nowrap font-mono text-[9px] font-semibold uppercase tracking-[0.08em] text-dim'

/** The section head row in the main column (title + optional count). */
const sectionHeadCls = 'flex items-center gap-2.5 px-[18px] py-3.5'

/** The section title face. */
const sectionTitleCls = 'font-display text-[15px] font-medium text-bright'

/** The section count face. */
const sectionCountCls = 'ml-auto font-mono text-[9.5px] uppercase tracking-[0.12em] text-dim'

/** The body of a section that flows its children as a wrapping row of chips. */
const chipBodyCls = 'flex flex-wrap items-start gap-2.5 px-[18px] py-[13px]'

/** The body of a section that renders a plain block of text. */
const blockBodyCls = 'min-h-5 px-[18px] py-3.5'

interface DetailPageProps {
  /** Path the back link navigates to, e.g. "/operators". */
  to: string
  /** Noun shown on the back link, e.g. "operators". */
  label: string
  /** Noun used on the loading line, e.g. "operator". */
  noun: string
  /** The current error, or null/undefined when the screen is healthy. */
  error?: string | null
  /** True while the screen has no data yet: the shell shows the loading line. */
  loading?: boolean
  children: ReactNode
}

/**
 * The page shell every detail screen shares: the back link, the error banner
 * and the loading placeholder, with the screen's own banner and body as
 * children. While `loading` is set (and nothing has failed) the shell shows
 * the "loading …" line instead of the card.
 */
export function DetailPage({ to, label, noun, error, loading, children }: DetailPageProps) {
  return (
    <main className="content">
      <button type="button" className="back-link" onClick={() => navigate(to)}>
        ← Back to {label}
      </button>

      {error && (
        <div
          className="rounded-md border border-[rgba(255,122,122,0.35)] bg-[rgba(255,122,122,0.08)] px-3.5 py-[11px] text-[12.5px] font-semibold text-err"
          role="alert"
        >
          {error}
        </div>
      )}

      {loading && !error && (
        <div className="px-0.5 py-1.5 font-mono text-[10.5px] tracking-[0.06em] text-dim">loading {noun}…</div>
      )}

      {!loading && children}
    </main>
  )
}

interface DetailHeadProps {
  /** Avatar identity: the initial letter and its palette pair. */
  avatar: { letter: string; color: string; fg: string }
  /** The uppercase eyebrow above the title, e.g. "Operator". */
  kicker: string
  /** The screen title, e.g. the operator, provider or secret name. */
  title: ReactNode
  /** The line under the title: an id, a base URL, or a last-updated stamp. */
  subtitle?: ReactNode
  /** Optional prose under the subtitle, e.g. an operator description. */
  description?: ReactNode
  /** The banner controls: toggles, buttons and the status line, right-aligned. */
  actions: ReactNode
  /** The optional status line under the controls: a badge, counter, or run status. */
  status?: ReactNode
}

/**
 * The banner card: dark face, avatar column, title column and controls column.
 * Every detail screen renders the same three-column banner and only differs in
 * the content it supplies.
 */
export function DetailHead({ avatar, kicker, title, subtitle, description, actions, status }: DetailHeadProps) {
  return (
    <div className={bannerCls}>
      <Avatar letter={avatar.letter} color={avatar.color} fg={avatar.fg} size="lg" />
      <div className="min-w-0">
        <div className={kickerCls}>{kicker}</div>
        <h1 className={titleCls}>{title}</h1>
        {subtitle ? <div className={subtitleCls}>{subtitle}</div> : null}
        {description ? <p className={descriptionCls}>{description}</p> : null}
      </div>
      <div className={actionsCls}>
        {actions}
        {status != null && <span className={statusCls}>{status}</span>}
      </div>
    </div>
  )
}

interface DetailLayoutProps {
  /** The facts column: rows of label/value pairs, stacked above the main
   *  column below md so every control fits the viewport at phone widths. */
  facts: ReactNode
  children: ReactNode
}

/** The two-column facts/sidebar arrangement: facts on the left, sections on the right. */
export function DetailLayout({ facts, children }: DetailLayoutProps) {
  return (
    <div className="grid grid-cols-1 md:grid-cols-[220px_minmax(0,1fr)]">
      <aside className="flex min-w-0 flex-col border-b border-line md:border-b-0 md:border-r">{facts}</aside>
      <div className="flex min-w-0 flex-col">{children}</div>
    </div>
  )
}

interface DetailFactProps {
  /** The uppercase label over the value, e.g. "Model". */
  label: string
  /** True when the value is data (an id, a duration) and should render in mono. */
  mono?: boolean
  children: ReactNode
}

/** One facts row in the sidebar: an uppercase label over a value. */
export function DetailFact({ label, mono, children }: DetailFactProps) {
  return (
    <div className="min-w-0 border-t border-line first:border-t-0 px-[18px] py-[14px]">
      <div className="mb-1.5 font-mono text-[9px] font-bold uppercase tracking-[0.16em] text-dim">{label}</div>
      <div className={`truncate font-semibold text-bright ${mono ? 'font-mono text-[11px]' : 'text-[13px]'}`}>
        {children}
      </div>
    </div>
  )
}

interface DetailSectionProps {
  /** The section title, e.g. "Prompt". */
  title: string
  /** Right-aligned counter text, e.g. "3 targets". Omitted when there is none. */
  count?: ReactNode
  /** 'chips' (default) lays the children out as a wrapping row; 'block' renders a text block. */
  variant?: 'chips' | 'block'
  /** True for the last section: the divider under the body is omitted. */
  last?: boolean
  children: ReactNode
}

/**
 * One section of the main column: a head row (title + optional count) over a
 * body. The divider between sections belongs to the body, and the last
 * section's body has no bottom border — the card's own edge closes it.
 */
export function DetailSection({ title, count, variant = 'chips', last, children }: DetailSectionProps) {
  return (
    <>
      <div className={sectionHeadCls}>
        <span className={sectionTitleCls}>{title}</span>
        {count ? <span className={sectionCountCls}>{count}</span> : null}
      </div>
      <div
        className={`${variant === 'chips' ? chipBodyCls : blockBodyCls}${last ? '' : ' border-b border-line'}`}
      >
        {children}
      </div>
    </>
  )
}

/** The padded container the inline editor sits in when a detail page is in edit mode. */
export function DetailEditArea({ children }: { children: ReactNode }) {
  return <div className="flex flex-col p-[18px]">{children}</div>
}

/**
 * The card frame every detail screen wraps its banner and body in: the dark
 * rounded face that holds the banner, the facts/main layout or the editor.
 */
export function DetailCard({ children }: { children: ReactNode }) {
  return <div className="overflow-hidden rounded-[10px] border border-line bg-panel">{children}</div>
}