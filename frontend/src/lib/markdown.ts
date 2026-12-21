import { marked } from 'marked'
import DOMPurify from 'dompurify'

// Shared markdown renderer for assistant output (run session + chat drawer).
// marked -> HTML, then DOMPurify sanitizes down to a safe allowlist.
// Table tags are included so GFM tables render (the chat drawer used to drop them).
export function renderMarkdown(text: string): string {
  const raw = marked.parse(text, { async: false }) as string
  return DOMPurify.sanitize(raw, {
    ALLOWED_TAGS: [
      'h1', 'h2', 'h3', 'h4', 'h5', 'h6',
      'p', 'br', 'hr',
      'strong', 'em', 'del', 'code', 'pre',
      'ul', 'ol', 'li',
      'blockquote', 'a', 'span', 'div',
      'table', 'thead', 'tbody', 'tfoot', 'tr', 'th', 'td',
    ],
    ALLOWED_ATTR: ['href', 'title'],
  })
}