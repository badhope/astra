import DOMPurify from 'dompurify';
import { Marked } from 'marked';

const parser = new Marked({ async: false, breaks: true, gfm: true });

const ALLOWED_TAGS = [
  'a', 'blockquote', 'br', 'code', 'del', 'em', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6',
  'hr', 'li', 'ol', 'p', 'pre', 'strong', 'table', 'tbody', 'td', 'th', 'thead', 'tr', 'ul',
];
const ALLOWED_ATTR = ['href', 'title', 'class', 'target', 'rel'];

/** Render untrusted assistant markdown with marked, then sanitize with DOMPurify. */
export function renderMarkdown(text: string): string {
  const parsed = parser.parse(String(text || '')) as string;
  return DOMPurify.sanitize(parsed, {
    ALLOWED_TAGS,
    ALLOWED_ATTR,
    ALLOW_DATA_ATTR: false,
  });
}
