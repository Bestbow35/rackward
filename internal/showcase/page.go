package showcase

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
	"time"
)

// Part is one picture of a share: a capture (Width and Height, in CSS pixels)
// or a drawing (SVG).
type Part struct {
	Name          string // map | card | rack:<n>
	Title         string // "Network map", "Rack 1"
	SVG           string
	Width, Height int
}

// pageStyle is the share page's only style; the CSP allows it by hash.
const pageStyle = `:root{color-scheme:light dark}*{box-sizing:border-box}` +
	`body{margin:0;font-family:system-ui,-apple-system,'Segoe UI',Roboto,sans-serif;background:#f3f5f8;color:#1b1f24}` +
	`main{max-width:1500px;margin:0 auto;padding:24px 16px 48px}h1{font-size:1.6rem;margin:0 0 4px}` +
	`.sub{color:#5d6672;margin:0 0 24px;font-size:.9rem}figure{margin:0 0 28px;background:#fff;border:1px solid #d3d9e2;` +
	`border-radius:12px;padding:12px;overflow:hidden}figure svg,figure img{display:block;max-width:100%;height:auto;margin:0 auto}` +
	`figcaption{display:flex;justify-content:space-between;gap:12px;font-size:.85rem;color:#5d6672;padding:8px 4px 0}` +
	`a{color:#2f6fdb}@media (prefers-color-scheme:dark){body{background:#101317;color:#e8ebef}.sub,figcaption{color:#9aa4b0}` +
	`figure{background:#181c22;border-color:#363d48}a{color:#5b93f0}}`

// PageCSP is the Content-Security-Policy of a share page: no script, no
// connection, nothing from anywhere but the style above.
func PageCSP() string {
	sum := sha256.Sum256([]byte(pageStyle))
	return "default-src 'none'; style-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'; img-src 'self'; " +
		"frame-ancestors 'none'; base-uri 'none'; form-action 'none'"
}

// Page is a share's public page: its images, inline, with a download link
// for each. base is the share's path ("/share/<token>").
func Page(title string, parts []Part, taken time.Time, base string) []byte {
	title = firstNonEmpty(strings.TrimSpace(title), DefaultTitle)
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="en"><head><meta charset="utf-8">` +
		`<meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex,nofollow">` +
		`<meta name="referrer" content="no-referrer">`)
	fmt.Fprintf(&b, `<title>%s</title><style>%s</style></head><body><main>`, esc(title), pageStyle)
	fmt.Fprintf(&b, `<h1>%s</h1><p class="sub">A snapshot of a homelab, taken %s. Names and addresses are replaced.</p>`,
		esc(title), taken.UTC().Format("2 January 2006"))
	for i, p := range parts {
		file, pic := fmt.Sprintf("%s/%d.svg", esc(base), i+1), p.SVG
		if p.Width > 0 {
			file = fmt.Sprintf("%s/%d.png", esc(base), i+1)
			pic = fmt.Sprintf(`<img src="%s" width="%d" height="%d" alt="%s">`, file, p.Width, p.Height, esc(p.Title))
		}
		fmt.Fprintf(&b, `<figure>%s<figcaption><span>%s</span><a href="%s" download>Download</a></figcaption></figure>`, pic, esc(p.Title), file)
	}
	b.WriteString(`<p class="sub">Shared from a self-hosted Rackward. Read-only.</p></main></body></html>`)
	return []byte(b.String())
}
