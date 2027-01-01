// The class strings the registry list screens share.
//
// The three screens used to restate these: Operators and Providers wrote each one
// inline in their JSX, and Secrets declared the same set as seven private
// constants. The copies had already drifted — only the Secrets copy carried the
// add button's letter-spacing, and two of the three screens spaced their blocks
// 16px apart where the third used the 18px gap `.content` declares. They live
// here once, and `RegistryPage` — the only component that renders the shell — is
// the one consumer, so a fourth copy cannot appear.

/**
 * The page head: title, count line and the add button on one wrapping row, so the
 * header reflows instead of pushing the page into horizontal scroll at narrow
 * viewports.
 */
export const headCls = 'flex flex-wrap items-center gap-x-3 gap-y-2 px-0.5 pt-0.5'

/** The screen's title, in the display face. */
export const titleCls = 'm-0 font-display text-[22px] font-medium tracking-[0.01em] text-bright'

/** The count sub-line next to the title. */
export const subCls = 'font-mono text-[9.5px] uppercase tracking-[0.1em] text-dim'

/** The primary add button: accent face, compact height, monospace letter-spacing. */
export const addBtnCls =
  'ml-auto h-[34px] shrink-0 cursor-pointer rounded-md border-0 bg-accent px-[15px] font-sans text-xs font-bold tracking-[0.03em] text-[#17332E] shadow-[0_0_14px_rgba(178,237,223,0.22)] transition-[filter] hover:brightness-110'

/** The screen-only explanatory note, in a dashed box above the list. */
export const noteCls =
  'rounded-md border border-dashed border-line-2 px-3.5 py-2.5 font-sans text-[10.5px] leading-[1.75] tracking-[0.02em] text-dim'

/** The error banner. */
export const errorCls =
  'rounded-md border border-[rgba(255,122,122,0.35)] bg-[rgba(255,122,122,0.08)] px-3.5 py-[11px] text-[12.5px] font-semibold text-err'

/** The loading / empty line. */
export const stateCls = 'px-0.5 py-1.5 font-mono text-[10.5px] tracking-[0.06em] text-dim'

/** The create-card face. */
export const createCardCls = 'flex flex-col rounded-[10px] border border-line bg-panel p-[18px]'

/**
 * The wrapper below the head. One wrapper, one gap: the blocks inside it are 16px
 * apart on every screen, and the header and the note sit above it.
 */
export const bodyCls = 'flex flex-col gap-4'
