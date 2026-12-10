// Widget "mjpeg", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/mjpeg/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten for Rackward: the stream is read through Rackward, capped, and stops when the page closes.

package widgets

import (
	"context"
	"net/http"
)

func init() {
	register(&Def{
		Slug: "mjpeg", Name: "Camera (MJPEG)", Upstream: up("mjpeg"),
		URLHelp: "The camera's MJPEG stream (or snapshot) address, e.g. http://camera/video.mjpg.",
		Auth:    Auth{Kind: AuthBasic},
		Inputs: []Input{userInput, passInput,
			{Name: "fit", Label: "Fit", Type: "select", Options: []string{"contain", "cover"}, Default: "contain"}},
		Adapter: AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
			// One look at the stream: the camera answers with a picture or an MJPEG stream.
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL(""), nil)
			if err != nil {
				return nil, err
			}
			if c.sign != nil {
				c.sign(req)
			}
			req.Header.Set("Accept", "multipart/x-mixed-replace, image/*")
			resp, err := c.HC.Do(req)
			if err != nil {
				return nil, err
			}
			_ = resp.Body.Close()
			if _, err := streamType(resp); err != nil {
				return nil, err
			}
			return Docs{"camera": true}, nil
		}),
		Fields: []Field{
			{Key: "stream", Label: "Camera", Format: FStream, Default: true, From: []string{"camera"}, Value: func(_ Docs, c *Conf) (any, error) {
				if c.In("fit") == "cover" {
					return "cover", nil
				}
				return "contain", nil
			}},
		},
		Guide: Guide{
			Needs: "The camera's MJPEG address, reachable from Rackward, and its user name and password if it asks for one.",
			Steps: []string{"Find the camera's MJPEG (or snapshot) address in its manual or web page, e.g. /video.mjpg or /cgi-bin/mjpg/video.cgi.",
				"Use a camera user that can only view."},
			ReadOnly: "Rackward sends only GET requests to the camera. The page gets the stream through Rackward, so the camera stays on the LAN; at most 4 streams run at once, each for 30 minutes before the page opens it again, and a stream stops when the page closes.",
			Failures: []string{"Not an MJPEG stream: the address is the camera's web page; use the stream's own address.",
				"HTTP 401: wrong user name or password (only basic authentication is supported)."},
		},
	})
}
