package alert

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/nicholas-fedor/shoutrrr"
	"github.com/nicholas-fedor/shoutrrr/pkg/router"
	"github.com/nicholas-fedor/shoutrrr/pkg/types"
)

// SendTimeout bounds one message to one target.
const SendTimeout = 15 * time.Second

// Sender delivers one message to one shoutrrr URL.
type Sender interface {
	Send(ctx context.Context, url, title, body string) error
}

// Shoutrrr sends through github.com/nicholas-fedor/shoutrrr.
type Shoutrrr struct{}

// Send delivers title + body, bounded by ctx and SendTimeout. The native
// services shoutrrr does not cover (native.go) are sent directly.
func (Shoutrrr) Send(ctx context.Context, url, title, body string) error {
	ctx, cancel := context.WithTimeout(ctx, SendTimeout)
	defer cancel()
	if isNative(url) {
		if err := sendNative(ctx, url, title, body); err != nil {
			return errors.New(Redact(err.Error(), url))
		}
		return nil
	}
	params := types.Params{"title": title}
	if body == "" { // a notice without a link: Gotify and Pushover refuse a message without text
		body, params = title, types.Params{}
	}
	if err := shoutrrr.SendContext(ctx, url, body, &params); err != nil {
		return errors.New(Redact(err.Error(), url))
	}
	return nil
}

// ValidateURL checks that shoutrrr knows the URL's service, without sending
// anything or initialising the service (some services connect while doing
// that). The full URL is checked by the first send (the test button). The
// error never contains the URL.
func ValidateURL(url string) error {
	if isNative(url) {
		return validateNative(url)
	}
	r, err := router.NewWithOptions(nil, types.SenderOptions{})
	if err != nil {
		return errors.New(Redact(err.Error(), url))
	}
	scheme, _, err := r.ExtractServiceName(url)
	if err != nil {
		return errors.New(Redact(err.Error(), url))
	}
	if _, err := r.NewService(scheme); err != nil {
		return fmt.Errorf("unknown notification service %q", Service(url))
	}
	return nil
}

// Service is a target URL's service name (ntfy, telegram…), safe to show.
func Service(url string) string {
	if i := strings.Index(url, "://"); i > 0 {
		s := url[:i]
		if j := strings.IndexByte(s, '+'); j > 0 {
			s = s[:j] // generic+https → generic
		}
		return strings.ToLower(s)
	}
	return "?"
}

var urlLike = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"']+`)

// Redact removes the target URL and anything URL-shaped from an error text:
// shoutrrr URLs (and the API URLs services build from them) carry tokens.
func Redact(msg, url string) string {
	if url != "" {
		msg = strings.ReplaceAll(msg, url, "<target>")
	}
	msg = urlLike.ReplaceAllString(msg, "<url>")
	if len(msg) > 300 {
		msg = msg[:300] + "…"
	}
	return msg
}

// sendTo delivers to a named target, returning a redacted error.
func sendTo(ctx context.Context, s Sender, targets map[string]string, name, title, body string) error {
	url, ok := targets[name]
	if !ok || strings.TrimSpace(url) == "" {
		return fmt.Errorf("target %q is not configured", name)
	}
	if err := s.Send(ctx, url, title, body); err != nil {
		return errors.New(Redact(err.Error(), url))
	}
	return nil
}
