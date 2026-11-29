# internal/notes — M22 (decision 0037)
Pure rules for notes and runbooks, used by the API.

- `LooksSecret(text)`: a `password: x` / `token=x` pair, a pasted private key, or a 12+ character ASCII token mixing
  letters, digits and symbols (or 24+ letters and digits: a key). URLs, paths, e-mail addresses, hyphenated names
  and text with non-ASCII characters (`›`) are fine. Credentials locations that look secret are refused; notes get a
  warning.
- `Snippet(text, q, width)`: text around the first match for search results.
- `Inline(type)`: only PDFs and PNG / JPEG / GIF / WebP may be opened in the browser; everything else is downloaded.
