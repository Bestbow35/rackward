package alert

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Native notification services shoutrrr does not cover: the group-robot
// webhooks of WeCom (企业微信), Feishu (飞书) and DingTalk (钉钉). Their
// nested JSON bodies cannot go through a generic webhook target, so Rackward
// sends them itself:
//
//	wecom://<key>                    the key of …/webhook/send?key=<key>
//	feishu://<token>[?secret=<s>]    the token of …/bot/v2/hook/<token>
//	dingtalk://<token>[?secret=<s>]  the access_token of …/robot/send
//
// The secret, when the robot is configured for signing, signs the request
// (Feishu: in the body; DingTalk: in the query). Everything else still goes
// through shoutrrr.

// nativeEndpoints are the services' webhook bases; tests point them at a
// local server. The key/token is appended per service.
var nativeEndpoints = map[string]string{
	"wecom":    "https://qyapi.weixin.qq.com/cgi-bin/webhook/send",
	"feishu":   "https://open.feishu.cn/open-apis/bot/v2/hook",
	"dingtalk": "https://oapi.dingtalk.com/robot/send",
}

// nativeNow is the clock signing uses; tests fix it.
var nativeNow = time.Now

// isNative reports whether url is one of the native services above.
func isNative(url string) bool {
	_, ok := nativeEndpoints[Service(url)]
	return ok
}

// parseNative splits a native target URL into service, key/token and secret.
func parseNative(raw string) (service, key, secret string, err error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", "", "", errors.New("the target URL does not parse")
	}
	service = strings.ToLower(u.Scheme)
	if _, ok := nativeEndpoints[service]; !ok {
		return "", "", "", fmt.Errorf("unknown notification service %q", service)
	}
	key = u.Host + u.Path
	key = strings.Trim(key, "/")
	if key == "" || strings.ContainsAny(key, "/ ") {
		return "", "", "", fmt.Errorf("%s: the URL needs the robot's key, like %s://<key>", service, service)
	}
	return service, key, u.Query().Get("secret"), nil
}

// validateNative checks a native target URL without sending anything.
func validateNative(raw string) error {
	_, _, _, err := parseNative(raw)
	return err
}

// sendNative delivers title + body as one text message to a native target.
// The error never contains the key or the URL.
func sendNative(ctx context.Context, raw, title, body string) error {
	service, key, secret, err := parseNative(raw)
	if err != nil {
		return err
	}
	text := title
	if body != "" {
		text = title + "\n" + body
	}
	endpoint := nativeEndpoints[service]
	var payload any
	switch service {
	case "wecom":
		endpoint += "?key=" + url.QueryEscape(key)
		payload = map[string]any{"msgtype": "text", "text": map[string]any{"content": shorten(text, wecomMax)}}
	case "feishu":
		endpoint += "/" + url.PathEscape(key)
		m := map[string]any{"msg_type": "text", "content": map[string]any{"text": text}}
		if secret != "" {
			ts := strconv.FormatInt(nativeNow().Unix(), 10)
			m["timestamp"] = ts
			m["sign"] = feishuSign(ts, secret)
		}
		payload = m
	case "dingtalk":
		q := url.Values{"access_token": {key}}
		if secret != "" {
			ts := strconv.FormatInt(nativeNow().UnixMilli(), 10)
			q.Set("timestamp", ts)
			q.Set("sign", dingtalkSign(ts, secret))
		}
		endpoint += "?" + q.Encode()
		payload = map[string]any{"msgtype": "text", "text": map[string]any{"content": text}}
	}
	return postNative(ctx, service, endpoint, payload)
}

// wecomMax is the longest text WeCom takes, in bytes: it refuses a longer one.
const wecomMax = 2048

// shorten cuts text to n bytes, between characters, and keeps its last line:
// that is where the link is.
func shorten(text string, n int) string {
	if len(text) <= n {
		return text
	}
	end := "…"
	if i := strings.LastIndexByte(text, '\n'); i >= 0 && len(text)-i < n/2 {
		end += text[i:]
	}
	cut := n - len(end)
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + end
}

// feishuSign is Feishu's robot signature: HMAC-SHA256 with the key
// "<timestamp>\n<secret>" over an empty message, base64.
func feishuSign(timestamp, secret string) string {
	mac := hmac.New(sha256.New, []byte(timestamp+"\n"+secret))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// dingtalkSign is DingTalk's robot signature: HMAC-SHA256 with the secret as
// key over "<timestamp>\n<secret>", base64 (the caller URL-encodes it).
func dingtalkSign(timestamp, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "\n" + secret))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// postNative POSTs payload as JSON and turns a non-zero errcode/code reply
// (WeCom/DingTalk use errcode, Feishu code) into an error without the key.
func postNative(ctx context.Context, service, endpoint string, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		return fmt.Errorf("%s: %s", service, Redact(err.Error(), endpoint))
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %s", service, Redact(err.Error(), endpoint))
	}
	defer func() { _ = resp.Body.Close() }()
	rb, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var reply struct {
		ErrCode *int   `json:"errcode"`
		Code    *int   `json:"code"`
		ErrMsg  string `json:"errmsg"`
		Msg     string `json:"msg"`
	}
	_ = json.Unmarshal(rb, &reply)
	code := 0
	if reply.ErrCode != nil {
		code = *reply.ErrCode
	} else if reply.Code != nil {
		code = *reply.Code
	}
	if resp.StatusCode != http.StatusOK || code != 0 {
		msg := reply.ErrMsg
		if msg == "" {
			msg = reply.Msg
		}
		if msg == "" {
			msg = resp.Status
		}
		return fmt.Errorf("%s refused the message (%d): %s", service, code, Redact(msg, endpoint))
	}
	return nil
}
