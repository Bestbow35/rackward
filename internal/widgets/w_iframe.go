// Widget "iframe", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/iframe/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten for Rackward: the page's CSP allows frames from the configured origins only, and the frame is sandboxed.

package widgets

import "context"

// frameHeights are the iframe sizes offered (CSS pixels).
var frameHeights = map[string]int{"small": 240, "medium": 360, "large": 480, "tall": 720}

func init() {
	register(&Def{
		Slug: "iframe", Name: "Embedded page", Upstream: up("iframe"),
		URLHelp: "The page to show (http(s)://…). Rackward allows frames from this page's origin only.",
		Local:   true,
		Inputs: []Input{{Name: "height", Label: "Height", Type: "select", Options: []string{"small", "medium", "large", "tall"}, Default: "small"},
			{Name: "scroll", Label: "Allow scrolling", Type: "bool", Default: "true"}},
		Adapter: AdapterFunc(func(_ context.Context, _ *Client, _ *Conf, _ []string) (Docs, error) {
			return Docs{"page": true}, nil // the browser loads the page; Rackward makes no request
		}),
		Fields: []Field{
			{Key: "frame", Label: "Page", Format: FFrame, Default: true, From: []string{"page"}, Value: func(_ Docs, c *Conf) (any, error) {
				if _, err := FrameOrigin(c.URL); err != nil {
					return nil, err
				}
				h := frameHeights[c.In("height")]
				if h == 0 {
					h = frameHeights["small"]
				}
				return Frame{Src: c.URL, Height: h, Scroll: c.In("scroll") != "false"}, nil
			}},
		},
		Guide: Guide{
			Needs: "The address of a page that lets itself be framed.",
			Steps: []string{"Paste the page's address. Rackward adds that page's origin, and only it, to its own frame policy.",
				"Many apps forbid framing (X-Frame-Options or frame-ancestors); allow Rackward's address there, or the frame stays empty."},
			ReadOnly: "Rackward makes no request: your browser loads the page, in a sandboxed frame.",
			Failures: []string{"The frame is empty: the page forbids being framed (check the browser console).",
				"Mixed content: an http:// page doesn't load in Rackward served over https://."},
		},
	})
}
