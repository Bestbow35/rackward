# internal/notes — M22 (decision 0037)
Pure rules for notes and runbooks, used by the API.

- `LooksSecret(text)`: a `password: x` / `token=x` pair, a pasted private key, or a 12+ character ASCII token mixing
  letters, digits and symbols (or 24+ letters and digits: a key). URLs, paths, e-mail addresses, hyphenated names
  and text with non-ASCII characters (`›`) are fine. Credentials locations that look secret are refused; notes get a
  warning.
- `Snippet(text, q, width)`: text around the first match for search results.
- Links (M29, decision 0057, `links.go`): `ParseLinks(text)` reads `[[Note title]]`, `[[note:<id>|label]]`, `[[device:<id>|label]]`
  and `[[service:<number>|label]]` outside `` `code` `` and fenced blocks (a backslash turns one off; at most 500 per note);
  `RewriteLinks(text, fn)` replaces them (the export, the DR document); `PlainLinks` writes the label or target;
  `LowerTitle` is how titles are compared. `web/src/markdown.tsx` reads them by the same rules: change both together.
- `Inline(type)`: only PDFs and PNG / JPEG / GIF / WebP may be opened in the browser; everything else is downloaded.
