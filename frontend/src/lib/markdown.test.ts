// Pins the HTML the markdown renderer emits for the constructs the inspectability UI
// relies on: GFM tables, autolinks, code spans and fences, link reference definitions,
// and nested/indented lists. The renderer is marked plus a DOMPurify allowlist, so the
// assertions pin the post-sanitize output — the exact markup the chat drawer mounts.
import { describe, expect, it } from 'vitest'
import { renderMarkdown } from './markdown'

describe('renderMarkdown', () => {
  it('renders GFM tables with the ad the sanitizer allows', () => {
    // table/thead/tbody/tfoot/tr/th/td are all on the allowlist, so the full
    // table structure survives sanitization instead of being dropped.
    const out = renderMarkdown('| Name | Qty |\n| ---- | --- |\n| App  | 2   |')
    expect(out).toBe(
      '<table>\n<thead>\n<tr>\n<th>Name</th>\n<th>Qty</th>\n</tr>\n</thead>\n' +
        '<tbody><tr>\n<td>App</td>\n<td>2</td>\n</tr>\n</tbody></table>\n',
    )
  })

  it('autolinks URLs and email addresses, including underscores in domains', () => {
    const out = renderMarkdown('Visit https://example.com/a_b?x=1 and mail me@example.com.')
    expect(out).toBe(
      '<p>Visit <a href="https://example.com/a_b?x=1">https://example.com/a_b?x=1</a> ' +
        'and mail <a href="mailto:me@example.com">me@example.com</a>.</p>\n',
    )
  })

  it('autolinks angle-bracketed URLs with an underscored domain', () => {
    expect(renderMarkdown('<https://example.com/a_b>')).toBe(
      '<p><a href="https://example.com/a_b">https://example.com/a_b</a></p>\n',
    )
  })

  it('renders inline code spans, ending the span at an escaped backtick', () => {
    // A backslash-escaped backtick does not close the span, so the trailing
    // backtick and the rest of the line stay literal text.
    expect(renderMarkdown('Use `a\\`b` here')).toBe('<p>Use <code>a\\</code>b` here</p>\n')
  })

  it('renders backtick runs adjacent to an escaped backtick as a code span', () => {
    expect(renderMarkdown('``a`b``')).toBe('<p><code>a`b</code></p>\n')
  })

  it('renders fenced code blocks inside a paragraph-adjacent context', () => {
    expect(renderMarkdown('Use `a\\`b` code and ``x`` fences\n\n```\ncode\n```')).toBe(
      '<p>Use <code>a\\</code>b` code and <code>x</code> fences</p>\n' +
        '<pre><code>code\n</code></pre>\n',
    )
  })

  it('resolves link reference definitions with a quoted title', () => {
    expect(renderMarkdown('See [the docs][ref].\n\n[ref]: https://example.com "Docs"')).toBe(
      '<p>See <a href="https://example.com" title="Docs">the docs</a>.</p>\n',
    )
  })

  it('does not treat a tab-separated label as a reference when the text spans a blank', () => {
    // A tab plus blank lines splits the link text, so the reference never matches
    // and the [ref] suffix is rendered as a literal autolink.
    const out = renderMarkdown('See [the\t\n\ndocs][ref].\n\n[ref]: https://example.com')
    expect(out).toBe('<p>See [the\t</p>\n<p>docs]<a href="https://example.com">ref</a>.</p>\n')
  })

  it('percent-encodes non-ASCII whitespace inside a reference destination', () => {
    // A non-breaking space does not terminate the destination, so it stays part
    // of the URL and comes out percent-encoded in the href.
    const out = renderMarkdown('See [docs][ref].\n\n[ref]:\u00A0https://example.com\u00A0"Docs"')
    expect(out).toBe(
      '<p>See <a href="%C2%A0https://example.com%C2%A0%22Docs%22">docs</a>.</p>\n',
    )
  })

  it('renders nested lists for two-space and three-space indentation', () => {
    expect(renderMarkdown('- top\n  - nested\n\n1. one\n   1. two')).toBe(
      '<ul>\n<li>top<ul>\n<li>nested</li>\n</ul>\n</li>\n</ul>\n' +
        '<ol>\n<li>one<ol>\n<li>two</li>\n</ol>\n</li>\n</ol>\n',
    )
  })

  it('keeps lazy continuation lines inside a list item', () => {
    // The unindented second line is a lazy continuation of the list item.
    expect(renderMarkdown('- a\nb\nc')).toBe('<ul>\n<li>a\nb\nc</li>\n</ul>\n')
  })

  it('renders indented code after a paragraph break', () => {
    expect(renderMarkdown('text\n\n    indented code')).toBe(
      '<p>text</p>\n<pre><code>indented code\n</code></pre>\n',
    )
  })

  it('emits strong, em, and strikethrough marks used in assistant replies', () => {
    expect(renderMarkdown('**bold**, *em*, and ~~del~~')).toBe(
      '<p><strong>bold</strong>, <em>em</em>, and <del>del</del></p>\n',
    )
  })
})