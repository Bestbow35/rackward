// Widget "bookorbit", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/bookorbit/widget.js, proxy.js and component.jsx. Homepage is
// licensed under the GNU GPL v3.0; this is a changed version: rewritten in Go
// for Rackward's server-side engine; a refused token means a new login (the
// refresh call isn't used). The library's totals moved in BookOrbit 3.13; both
// places are known, so there is no version to set.

package widgets

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

const (
	boLibrary    = "/api/v1/statistics/library-overview" // since 3.13
	boLibraryOld = "/api/v1/statistics/summary"
)

func init() {
	readAll := func(ctx context.Context, c *Client, conf *Conf, library string) (Docs, error) {
		paths := map[string]string{"library": library, "reading": "/api/v1/user-statistics/summary"}
		if key := conf.In("key"); key != "" {
			docs := Docs{}
			for name, p := range paths {
				v, err := c.GetJSON(ctx, p, map[string]string{"X-API-Key": key})
				if err != nil {
					return nil, err
				}
				docs[name] = v
			}
			return docs, nil
		}
		login := func() (string, error) {
			return loginToken(ctx, c, "/api/v1/auth/login", map[string]string{"username": conf.In("username"),
				"password": conf.In("password"), "clientKind": "native", "deviceLabel": "Rackward"}, "accessToken")
		}
		return bearerSession(ctx, c, login, paths)
	}
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		at := defaultStr(c.Session["library"], boLibrary)
		docs, err := readAll(ctx, c, conf, at)
		var se *httpx.StatusError
		if errors.As(err, &se) && se.Code == http.StatusNotFound && strings.HasSuffix(se.Path, at) {
			other := boLibrary
			if at == boLibrary {
				other = boLibraryOld
			}
			if docs, err = readAll(ctx, c, conf, other); err == nil {
				c.Session["library"] = other // an older version, or one updated since
			}
		}
		return docs, err
	})
	total := func(now, old string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			if v, ok := num(get(d, "library", now)); ok {
				return v, nil
			}
			return getNum(d, "library", old)
		}
	}
	lib, rd := []string{"library"}, []string{"reading"}
	register(&Def{
		Slug: "bookorbit", Name: "BookOrbit", Apps: []string{"bookorbit"}, Upstream: up("bookorbit", "widget.js", "proxy.js", "component.jsx"),
		Auth: Auth{Kind: AuthSession},
		Inputs: []Input{{Name: "key", Label: "API key", Type: "password", Secret: true, Help: "Or a username and password."},
			userInput, passInput},
		Adapter:    adapter,
		AllowWrite: []string{"POST /api/v1/auth/login"},
		Fields: []Field{
			{Key: "books", Label: "Books", Format: FNumber, Default: true, From: lib, Value: total("books", "totalBooks")},
			{Key: "authors", Label: "Authors", Format: FNumber, Default: true, From: lib, Value: total("authors", "totalAuthors")},
			{Key: "series", Label: "Series", Format: FNumber, From: lib, Value: total("series", "totalSeries")},
			{Key: "storage", Label: "Storage", Format: FBytes, From: lib, Value: total("storageBytes", "totalStorageBytes")},
			{Key: "reading", Label: "Reading", Format: FNumber, Default: true, From: rd, Path: "inProgressBooks"},
			{Key: "finished", Label: "Finished", Format: FNumber, Default: true, From: rd, Path: "completedBooks"},
		},
		Guide: Guide{
			Needs: "BookOrbit's address, and an API key or a user's name and password.",
			Steps: []string{"An API key is best: make one in BookOrbit's settings and type it here.",
				"Otherwise type a user's name and password; Reading and Finished count that user's progress."},
			ReadOnly: sessionReadOnly("BookOrbit", "the login, when there's no API key"),
			Failures: []string{"HTTP 401: the API key is wrong or was revoked.",
				"The login was refused: check the username and password."},
		},
	})
}
