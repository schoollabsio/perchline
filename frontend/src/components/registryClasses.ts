// The class strings for the registry page shell, declared once here and imported by
// RegistryPage, so the three list screens cannot drift into three private copies of
// the same rule (the Operators, Providers and Secrets screens used to declare their
// own copies — and they had already diverged).
//
// The screens are styled entirely with utilities: every row wraps, so the header
// reflows at phone widths instead of pushing the page into horizontal scroll.

/** The page wrapper: one column of blocks, 16px apart, inside `.content`. */
export const wrapperCls = 'flex min-h-0 flex-1 flex-col gap-4'

/** The header row: title, count and the add button on one wrapping row. */
export const headCls = 'flex flex-wrap items-center gap-x-3 gap-y-2 px-0.5 pt-0.5'

/** The page title. */
export const titleCls = 'm-0 font-display text-[22px] font-medium tracking-[0.01em] text-bright'

/** The count line next to the title. */
export const subCls = 'font-mono text-[9.5px] uppercase tracking-[0.1em] text-dim'

/** The primary add button: accent face, compact height. */
export const addBtnCls =
  'ml-auto h-[34px] shrink-0 cursor-pointer rounded-md border-0 bg-accent px-[15px] font-sans text-xs font-bold tracking-[0.03em] text-[#17332E] shadow-[0_0_14px_rgba(178,237,223,0.22)] transition-[filter] hover:brightness-110'

/** The dashed explanatory note under the header (only the Secrets screen fills it). */
export const noteCls =
  'rounded-md border border-dashed border-line-2 px-3.5 py-2.5 font-sans text-[10.5px] leading-[1.75] tracking-[0.02em] text-dim'

/** The error banner. */
export const errorCls =
  'rounded-md border border-[rgba(255,122,122,0.35)] bg-[rgba(255,122,122,0.08)] px-3.5 py-[11px] text-[12.5px] font-semibold text-err'

/** The loading / empty line. */
export const stateCls = 'px-0.5 py-1.5 font-mono text-[10.5px] tracking-[0.06em] text-dim'

/** The create-card face. */
export const createCardCls = 'flex flex-col rounded-[10px] border border-line bg-panel p-[18px]'