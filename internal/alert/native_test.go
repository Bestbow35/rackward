package alert

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// nativeServer records the last request and replies with reply.
func nativeServer(t *testing.T, service, reply string) (got *struct {
	path  string
	query url.Values
	body  map[string]any
},
) {
	t.Helper()
	got = &struct {
		path  string
		query url.Values
		body  map[string]any
	}{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.path = r.URL.Path
		got.query = r.URL.Query()
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got.body)
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	old := nativeEndpoints[service]
	nativeEndpoints[service] = srv.URL
	t.Cleanup(func() { nativeEndpoints[service] = old })
	return got
}

func TestNativeWeCom(t *testing.T) {
	got := nativeServer(t, "wecom", `{"errcode":0,"errmsg":"ok"}`)
	err := (Shoutrrr{}).Send(context.Background(), "wecom://fake-key-123", "pve-01 unreachable", "Since noon.")
	if err != nil {
		t.Fatal(err)
	}
	if got.query.Get("key") != "fake-key-123" {
		t.Errorf("key query = %q", got.query.Get("key"))
	}
	if got.body["msgtype"] != "text" {
		t.Errorf("msgtype = %v", got.body["msgtype"])
	}
	text, _ := got.body["text"].(map[string]any)
	if text["content"] != "pve-01 unreachable\nSince noon." {
		t.Errorf("content = %v", text["content"])
	}
}

func TestNativeFeishuSigned(t *testing.T) {
	got := nativeServer(t, "feishu", `{"code":0,"msg":"success"}`)
	old := nativeNow
	nativeNow = func() time.Time { return time.Unix(1700000000, 0) }
	t.Cleanup(func() { nativeNow = old })
	err := (Shoutrrr{}).Send(context.Background(), "feishu://fake-token?secret=fake-secret", "Disk full", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.path != "/fake-token" {
		t.Errorf("path = %q", got.path)
	}
	if got.body["msg_type"] != "text" || got.body["timestamp"] != "1700000000" {
		t.Errorf("body = %v", got.body)
	}
	content, _ := got.body["content"].(map[string]any)
	if content["text"] != "Disk full" {
		t.Errorf("text = %v", content["text"])
	}
	mac := hmac.New(sha256.New, []byte("1700000000\nfake-secret"))
	want := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if got.body["sign"] != want {
		t.Errorf("sign = %v, want %v", got.body["sign"], want)
	}
}

func TestNativeDingTalkSigned(t *testing.T) {
	got := nativeServer(t, "dingtalk", `{"errcode":0,"errmsg":"ok"}`)
	old := nativeNow
	nativeNow = func() time.Time { return time.UnixMilli(1700000000000) }
	t.Cleanup(func() { nativeNow = old })
	err := (Shoutrrr{}).Send(context.Background(), "dingtalk://fake-token?secret=fake-secret", "Disk full", "tank at 95%")
	if err != nil {
		t.Fatal(err)
	}
	if got.query.Get("access_token") != "fake-token" || got.query.Get("timestamp") != "1700000000000" {
		t.Errorf("query = %v", got.query)
	}
	mac := hmac.New(sha256.New, []byte("fake-secret"))
	mac.Write([]byte("1700000000000\nfake-secret"))
	want := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if got.query.Get("sign") != want {
		t.Errorf("sign = %v, want %v", got.query.Get("sign"), want)
	}
	text, _ := got.body["text"].(map[string]any)
	if got.body["msgtype"] != "text" || text["content"] != "Disk full\ntank at 95%" {
		t.Errorf("body = %v", got.body)
	}
}

func TestNativeErrorDoesNotLeakKey(t *testing.T) {
	nativeServer(t, "wecom", `{"errcode":93000,"errmsg":"invalid webhook url"}`)
	err := (Shoutrrr{}).Send(context.Background(), "wecom://fake-key-123", "t", "b")
	if err == nil || !strings.Contains(err.Error(), "93000") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "fake-key-123") {
		t.Errorf("error leaks the key: %v", err)
	}
	nativeServer(t, "feishu", `{"code":19021,"msg":"sign match fail"}`)
	err = (Shoutrrr{}).Send(context.Background(), "feishu://fake-token?secret=fake-secret", "t", "b")
	if err == nil || !strings.Contains(err.Error(), "19021") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "fake-token") || strings.Contains(err.Error(), "fake-secret") {
		t.Errorf("error leaks the token/secret: %v", err)
	}
}

func TestNativeValidateURL(t *testing.T) {
	for _, u := range []string{"wecom://fake-key", "feishu://fake-token", "feishu://fake-token?secret=x", "dingtalk://fake-token?secret=x"} {
		if err := ValidateURL(u); err != nil {
			t.Errorf("ValidateURL(%q) = %v", u, err)
		}
	}
	for _, u := range []string{"wecom://", "feishu://?secret=x", "dingtalk://"} {
		if err := ValidateURL(u); err == nil {
			t.Errorf("ValidateURL(%q) = nil, want an error", u)
		}
	}
}

func TestNativeWeComLongText(t *testing.T) {
	got := nativeServer(t, "wecom", `{"errcode":0}`)
	const link = "http://10.0.0.5:8080/#/alerts"
	if err := (Shoutrrr{}).Send(context.Background(), "wecom://k", "Disk full", strings.Repeat("磁盘已满", 400)+"\n"+link); err != nil {
		t.Fatal(err)
	}
	text, _ := got.body["text"].(map[string]any)
	c, _ := text["content"].(string)
	if len(c) > wecomMax || len(c) < wecomMax-4 || !utf8.ValidString(c) || !strings.HasPrefix(c, "Disk full\n磁盘") || !strings.HasSuffix(c, "…\n"+link) {
		t.Errorf("%d bytes: %q", len(c), c)
	}
}
