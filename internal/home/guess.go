package home

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Guess is what a pasted address is, for a new link (decision 0077): the
// address to save, with its scheme, and what to call the card.
type Guess struct {
	URL      string `json:"url"`
	Name     string `json:"name"` // "" = nothing to go by
	App      string `json:"app,omitempty"`
	AppName  string `json:"app_name,omitempty"`
	Category string `json:"category,omitempty"`
	Title    string `json:"title,omitempty"`
	Answered bool   `json:"answered"`        // a page answered
	Error    string `json:"error,omitempty"` // why nothing answered
}

// Candidates are the web addresses a pasted address may mean, in the order to
// try them: as typed when it has http:// or https://; else http, then https
// (https first on 443, 8443 and 9443). None = not a web address.
func Candidates(addr string) []string {
	addr = strings.TrimSpace(addr)
	if addr == "" || len(addr) > 2000 || strings.ContainsAny(addr, " \t\r\n") {
		return nil
	}
	if i := strings.Index(addr, "://"); i >= 0 {
		u, err := url.Parse(addr)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return nil
		}
		return []string{u.String()}
	}
	u, err := url.Parse("http://" + addr)
	if err != nil || u.Hostname() == "" || u.User != nil {
		return nil
	}
	httpURL := u.String()
	u.Scheme = "https"
	httpsURL := u.String()
	if p, _ := strconv.Atoi(u.Port()); p == 443 || p == 8443 || p == 9443 {
		return []string{httpsURL, httpURL}
	}
	return []string{httpURL, httpsURL}
}

// perGuess bounds one candidate's read: a port that doesn't answer leaves time
// for the next.
const perGuess = 6 * time.Second

// GuessAddress reads the page each candidate opens until one answers, and
// names the app it is. rd nil (pages aren't read) goes by the host name only.
// Each read gets at most perGuess; the first answer wins.
func GuessAddress(ctx context.Context, rd Reader, addr string) (Guess, bool) {
	cands := Candidates(addr)
	if len(cands) == 0 {
		return Guess{}, false
	}
	g := Guess{URL: cands[0]}
	var page Page
	if rd != nil {
		for _, c := range cands {
			rctx, cancel := context.WithTimeout(ctx, perGuess)
			p, _, err := rd.Read(rctx, c, false)
			cancel()
			if err != nil {
				if g.Error == "" {
					g.Error = plainError(err)
				}
				continue
			}
			g.URL, g.Answered, g.Error, page = c, true, "", p
			break
		}
	}
	g.Title = strings.TrimSpace(page.Title)
	a := (*App)(nil)
	if g.Answered {
		a = Identify(page)
	}
	if a == nil {
		a = ByLink(g.Title, g.URL)
	}
	switch {
	case a != nil:
		g.App, g.AppName, g.Name, g.Category = a.Slug, a.Name, a.Name, a.Category
	case NameFromTitle(g.Title) != "":
		g.Name = NameFromTitle(g.Title)
	default:
		g.Name = hostName(g.URL)
	}
	return g, true
}

// hostName is a name from an address's host name ("wiki.lan" → "Wiki"); ""
// for an IP address.
func hostName(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	h := u.Hostname()
	if h == "" || net.ParseIP(h) != nil {
		return ""
	}
	label, _, _ := strings.Cut(h, ".")
	if label == "" {
		return ""
	}
	return strings.ToUpper(label[:1]) + label[1:]
}

// plainError says in words why a pasted address didn't answer.
func plainError(err error) string {
	var cert *tls.CertificateVerificationError
	var unknown x509.UnknownAuthorityError
	var host x509.HostnameError
	var dns *net.DNSError
	switch {
	case errors.Is(err, errNotLocal):
		return "it's on the internet, and Rackward opens only addresses on your own network"
	case errors.As(err, &cert) || errors.As(err, &unknown) || errors.As(err, &host):
		return "its HTTPS certificate can't be checked (self-signed?)"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "nothing is listening on that port"
	case errors.As(err, &dns):
		return "that name doesn't resolve"
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded):
		return "it didn't answer in time"
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return err.Error()
}
