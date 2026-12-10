// Widget "jdownloader", ported from gethomepage/homepage v2.9.1
// (HOMEPAGE_REF): src/widgets/jdownloader/widget.js, proxy.js, tools.js and
// component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine. The
// sign-in and device list are GETs (MyJDownloader accepts both), the session
// is kept between reads, and the packages are also shown as a list.

package widgets

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

// jdAPI is MyJDownloader's fixed service (an internet widget).
const jdAPI = "https://api.jdownloader.org"

// jdRID makes a request ID (a test fixes it to match its recording).
var jdRID = func() int64 {
	n, err := rand.Int(rand.Reader, big.NewInt(1e13))
	if err != nil {
		return 1
	}
	return n.Int64()
}

// jdPackages is what queryPackages is asked for (Homepage's set).
var jdPackages = map[string]any{"bytesLoaded": true, "bytesTotal": true, "comment": false, "enabled": true,
	"eta": false, "priority": false, "finished": true, "running": true, "speed": true, "status": true,
	"childCount": false, "hosts": false, "saveTo": false, "maxResults": -1, "startAt": 0}

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		data, err := jdQuery(ctx, c, conf)
		if err != nil && c.Session["session"] != "" {
			// The session may have expired: sign in again once.
			clear(c.Session)
			data, err = jdQuery(ctx, c, conf)
		}
		if err != nil {
			return nil, redact(err, c.Session["session"])
		}
		return Docs{"packages": data}, nil
	})
	from := []string{"packages"}
	sum := func(key string, running bool) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			a, err := list(d, "packages", "")
			if err != nil {
				return nil, err
			}
			var s float64
			for _, m := range objs(a) {
				if running && truthy(m["finished"]) {
					continue
				}
				f, _ := num(m[key])
				s += f
			}
			return s, nil
		}
	}
	register(&Def{
		Slug: "jdownloader", Name: "JDownloader", Apps: []string{"jdownloader"},
		Upstream: up("jdownloader", "widget.js", "proxy.js", "tools.js", "component.jsx"),
		Auth:     Auth{Kind: AuthSession},
		Inputs: []Input{required(Input{Name: "username", Label: "MyJDownloader e-mail", Type: "text"}), required(passInput),
			required(Input{Name: "client", Label: "Device name", Type: "text", Help: "The JDownloader's name in MyJDownloader."})},
		NoURL:      true,
		Internet:   true,
		Calls:      []string{"api.jdownloader.org"},
		Adapter:    adapter,
		AllowWrite: []string{"POST /t_*/downloadsV2/queryPackages"},
		Fields: []Field{
			{Key: "downloadCount", Label: "Queue", Format: FNumber, Default: true, From: from, Value: lenOf("packages", "")},
			{Key: "downloadTotalBytes", Label: "Size", Format: FBytes, Default: true, From: from, Value: sum("bytesTotal", false)},
			{Key: "downloadBytesRemaining", Label: "Remaining", Format: FBytes, Default: true, From: from,
				Value: func(d Docs, c *Conf) (any, error) {
					t, err := sum("bytesTotal", false)(d, c)
					if err != nil {
						return nil, err
					}
					l, _ := sum("bytesLoaded", false)(d, c)
					return t.(float64) - l.(float64), nil
				}},
			{Key: "downloadSpeed", Label: "Speed", Format: FBitRate, Default: true, From: from,
				Value: func(d Docs, c *Conf) (any, error) {
					s, err := sum("speed", true)(d, c)
					if err != nil {
						return nil, err
					}
					return s.(float64) * 8, nil
				}},
			{Key: "queue", Label: "Packages", Format: FList, From: from,
				Value: func(d Docs, _ *Conf) (any, error) {
					a, err := list(d, "packages", "")
					if err != nil {
						return nil, err
					}
					items := []Item{}
					for _, m := range objs(a) {
						if truthy(m["finished"]) {
							continue
						}
						t, _ := num(m["bytesTotal"])
						l, _ := num(m["bytesLoaded"])
						p := pct(l, t)
						items = append(items, Item{Title: str(m, "name"), Sub: str(m, "status"), Progress: &p})
					}
					return items, nil
				}},
		},
		Guide: Guide{
			Needs: "A MyJDownloader account (e-mail and password) and the name of the JDownloader in it. " +
				"This widget calls my.jdownloader.org, an internet service.",
			Steps: []string{"In JDownloader open Settings → MyJDownloader, sign in and note the device name.",
				"Type the same e-mail, password and device name here."},
			ReadOnly: "Rackward signs in and lists devices with GET requests, then sends one POST: queryPackages, " +
				"which reads the download list. Any other device call (adding or removing links) is refused before it leaves.",
			Failures: []string{"MyJDownloader refused the sign-in: the e-mail or password is wrong.",
				"No device named …: the device name differs from the one in MyJDownloader, or JDownloader isn't connected."},
		},
	})
}

// jdQuery signs in (or reuses the session), finds the device and reads its
// packages.
func jdQuery(ctx context.Context, c *Client, conf *Conf) (any, error) {
	email := strings.ToLower(strings.TrimSpace(conf.In("username")))
	login := sha256.Sum256([]byte(email + conf.In("password") + "server"))
	device := sha256.Sum256([]byte(email + conf.In("password") + "device"))
	s := c.Session
	if s["session"] == "" {
		rid := jdRID()
		q := "/my/connect?" + jdQueryString("appKey", "rackward", "email", email, "rid", fmt.Sprint(rid))
		var out struct {
			SessionToken string `json:"sessiontoken"`
			RID          int64  `json:"rid"`
		}
		if err := jdGet(ctx, c, q, login[:], &out); err != nil {
			var se *httpx.StatusError
			if errors.As(err, &se) && (se.Code == http.StatusForbidden || se.Code == http.StatusUnauthorized) {
				return nil, errorText("MyJDownloader refused the sign-in: check the e-mail and password")
			}
			return nil, err
		}
		if out.RID != rid {
			return nil, errorText("MyJDownloader answered another request (request ID mismatch)")
		}
		tok, err := hex.DecodeString(out.SessionToken)
		if err != nil || len(tok) == 0 {
			return nil, errorText("MyJDownloader sent no session")
		}
		server := sha256.Sum256(append(login[:], tok...))
		dev := sha256.Sum256(append(device[:], tok...))
		s["session"], s["server"], s["device"] = out.SessionToken, hex.EncodeToString(server[:]), hex.EncodeToString(dev[:])
	}
	server, _ := hex.DecodeString(s["server"])
	dev, _ := hex.DecodeString(s["device"])
	if s["id"] == "" {
		q := "/my/listdevices?" + jdQueryString("sessiontoken", s["session"], "rid", fmt.Sprint(jdRID()))
		var out struct {
			List []struct {
				Name string `json:"name"`
				ID   string `json:"id"`
			} `json:"list"`
		}
		if err := jdGet(ctx, c, q, server, &out); err != nil {
			return nil, err
		}
		for _, d := range out.List {
			if d.Name == conf.In("client") {
				s["id"] = d.ID
			}
		}
		if s["id"] == "" {
			return nil, fmt.Errorf("no device named %q in MyJDownloader (is JDownloader running and connected?)", conf.In("client"))
		}
	}
	params, _ := json.Marshal(jdPackages)
	rid := jdRID()
	body, _ := json.Marshal(map[string]any{"apiVer": 1, "rid": rid, "url": "/downloadsV2/queryPackages",
		"params": []string{string(params)}})
	enc, err := jdEncrypt(body, dev)
	if err != nil {
		return nil, err
	}
	path := jdAPI + "/t_" + url.PathEscape(s["session"]) + "_" + url.PathEscape(s["id"]) + "/downloadsV2/queryPackages"
	b, _, err := c.Do(ctx, http.MethodPost, path, []byte(enc),
		map[string]string{"Content-Type": "application/aesjson-jd; charset=utf-8"}, true)
	if err != nil {
		return nil, err
	}
	plain, err := jdDecrypt(string(b), dev)
	if err != nil {
		return nil, err
	}
	var out struct {
		Data any   `json:"data"`
		RID  int64 `json:"rid"`
	}
	if err := json.Unmarshal(plain, &out); err != nil {
		return nil, errorText("MyJDownloader: the package list isn't JSON")
	}
	if out.RID != rid {
		return nil, errorText("MyJDownloader answered another request (request ID mismatch)")
	}
	return out.Data, nil
}

// jdQueryString joins key/value pairs in order (the signature covers them as sent).
func jdQueryString(kv ...string) string {
	var parts []string
	for i := 0; i+1 < len(kv); i += 2 {
		parts = append(parts, url.QueryEscape(kv[i])+"="+url.QueryEscape(kv[i+1]))
	}
	return strings.Join(parts, "&")
}

// jdGet signs a server call with key, sends it and decrypts the answer into out.
func jdGet(ctx context.Context, c *Client, q string, key []byte, out any) error {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(q))
	b, _, err := c.Do(ctx, http.MethodGet, jdAPI+q+"&signature="+hex.EncodeToString(mac.Sum(nil)), nil, nil, true)
	if err != nil {
		return err
	}
	plain, err := jdDecrypt(string(b), key)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(plain, out); err != nil {
		return errorText("MyJDownloader: the answer isn't JSON")
	}
	return nil
}

// jdDecrypt opens MyJDownloader's base64 AES-128-CBC answer: the first half
// of key is the IV, the second the key.
func jdDecrypt(b64 string, key []byte) ([]byte, error) {
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil || len(data) == 0 || len(data)%aes.BlockSize != 0 {
		return nil, errorText("MyJDownloader: the answer isn't encrypted as expected (wrong password?)")
	}
	blk, err := aes.NewCipher(key[16:32])
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(data))
	cipher.NewCBCDecrypter(blk, key[:16]).CryptBlocks(out, data)
	n := int(out[len(out)-1])
	if n == 0 || n > aes.BlockSize || n > len(out) || !bytes.Equal(out[len(out)-n:], bytes.Repeat([]byte{byte(n)}, n)) {
		return nil, errorText("MyJDownloader: the answer doesn't decrypt (wrong password?)")
	}
	return out[:len(out)-n], nil
}

// jdEncrypt is jdDecrypt's other half (a device call's body).
func jdEncrypt(plain, key []byte) (string, error) {
	blk, err := aes.NewCipher(key[16:32])
	if err != nil {
		return "", err
	}
	n := aes.BlockSize - len(plain)%aes.BlockSize
	data := append(append([]byte{}, plain...), bytes.Repeat([]byte{byte(n)}, n)...)
	cipher.NewCBCEncrypter(blk, key[:16]).CryptBlocks(data, data)
	return base64.StdEncoding.EncodeToString(data), nil
}
