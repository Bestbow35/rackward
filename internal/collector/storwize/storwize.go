// Package storwize reads an IBM Storwize (V3500, V3700, V5000, V7000) or SAN
// Volume Controller over SSH with a user of its Monitor role (decision 0197):
// the system and its network ports, and with health its enclosures, canisters,
// power supplies, batteries, drives, arrays, pools and volumes.
//
// Read-only: the Monitor role can only look, and Rackward only ever sends the
// fixed commands below. The password isn't sent before the system has shown the
// SSH key that was entered with the source.
package storwize

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
)

// Kind is the collector type name.
const Kind = "storwize"

// FileMissing lists the parts that couldn't be read.
const FileMissing = "_missing.txt"

type command struct{ name, line string }

// A comma separates the values: addresses hold colons.
var (
	always     = []command{{"lssystem", "lssystem -delim ,"}, {"lsportip", "lsportip -delim ,"}}
	withHealth = []command{{"lsenclosure", "lsenclosure -delim ,"}, {"lsenclosurecanister", "lsenclosurecanister -delim ,"},
		{"lsenclosurepsu", "lsenclosurepsu -delim ,"}, {"lsenclosurebattery", "lsenclosurebattery -delim ,"},
		{"lsenclosurestats", "lsenclosurestats -delim ,"}, {"lsdrive", "lsdrive -bytes -delim ,"}, {"lsarray", "lsarray -bytes -delim ,"},
		{"lsmdiskgrp", "lsmdiskgrp -bytes -delim ,"}, {"lsvdisk", "lsvdisk -bytes -delim ,"}}
)

// File is a command's raw file.
func File(name string) string { return name + ".txt" }

const (
	callTimeout = 30 * time.Second
	maxOutput   = 8 << 20
)

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, _ *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.Storwize {
			if c.Enabled {
				out = append(out, New(c))
			}
		}
		return out, nil
	})
}

// Collector reads one system.
type Collector struct {
	cfg        config.Storwize
	host, addr string
}

// New builds a collector from its config entry.
func New(c config.Storwize) *Collector {
	x := &Collector{cfg: c, host: strings.Trim(c.Target, "[]"), addr: c.Target}
	if h, _, err := net.SplitHostPort(c.Target); err == nil {
		x.host = h
	} else {
		x.addr = net.JoinHostPort(x.host, "22")
	}
	return x
}

// Name implements collector.Collector.
func (c *Collector) Name() string { return c.cfg.Name }

// Kind implements collector.Collector.
func (c *Collector) Kind() string { return Kind }

// Collect implements collector.Collector.
func (c *Collector) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := c.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return c.Parse(raw)
}

// Parse implements collector.Fetcher.
func (c *Collector) Parse(raw collector.Raw) (*collector.Snapshot, error) {
	return parse(c.cfg.Name, raw, c.host)
}

// Parse is the registered parser (probe -replay, tests).
func Parse(name string, raw collector.Raw) (*collector.Snapshot, error) { return parse(name, raw, "") }

// errKey: the system's key isn't the one entered. It is checked before the
// login, so the password hasn't been sent.
type errKey struct{ got, want string }

func (e errKey) Error() string {
	if e.want == "" {
		return "the system shows the SSH key " + e.got + ". Copy it into \"SSH key fingerprint\" and test again. Nothing was sent to it yet"
	}
	return "the system shows another SSH key than the one entered, so the password wasn't sent. It shows " + e.got +
		": enter that one if the system was reinstalled or replaced, else find out what answers at this address"
}

func (c *Collector) dial(ctx context.Context) (*ssh.Client, error) {
	d := net.Dialer{Timeout: callTimeout}
	conn, err := d.DialContext(ctx, "tcp", c.addr)
	if err != nil {
		return nil, fmt.Errorf("storwize: %w", err)
	}
	if err := conn.SetDeadline(time.Now().Add(callTimeout)); err != nil {
		_ = conn.Close()
		return nil, err
	}
	// Firmware of this age only knows algorithms that are off by default now.
	now, old := ssh.SupportedAlgorithms(), ssh.InsecureAlgorithms()
	want := strings.TrimSpace(c.cfg.HostKey)
	var wrong *errKey
	cfg := &ssh.ClientConfig{
		User: c.cfg.Username,
		Auth: []ssh.AuthMethod{ssh.Password(c.cfg.Password), ssh.KeyboardInteractive(func(_, _ string, q []string, echo []bool) ([]string, error) {
			out := make([]string, len(q))
			for i := range q {
				if !echo[i] {
					out[i] = c.cfg.Password
				}
			}
			return out, nil
		})},
		HostKeyAlgorithms: slices.DeleteFunc(slices.Concat(now.HostKeys, old.HostKeys), func(a string) bool { return strings.Contains(a, "dss") }),
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
			if got := ssh.FingerprintSHA256(k); got != want {
				wrong = &errKey{got, want}
				return *wrong
			}
			return nil
		},
	}
	cfg.KeyExchanges = slices.Concat(now.KeyExchanges, old.KeyExchanges)
	cfg.Ciphers = slices.Concat(now.Ciphers, old.Ciphers)
	cfg.MACs = slices.Concat(now.MACs, old.MACs)
	cc, chans, reqs, err := ssh.NewClientConn(conn, c.addr, cfg)
	if err != nil {
		_ = conn.Close()
		switch {
		case wrong != nil:
			return nil, fmt.Errorf("storwize: %w", *wrong)
		case strings.Contains(err.Error(), "unable to authenticate"):
			return nil, errors.New("storwize: the account was refused: check the username and password")
		}
		return nil, fmt.Errorf("storwize: %w", err)
	}
	return ssh.NewClient(cc, chans, reqs), conn.SetDeadline(time.Time{})
}

type capped struct{ bytes.Buffer }

func (b *capped) Write(p []byte) (int, error) {
	if b.Len()+len(p) > maxOutput {
		return 0, io.ErrShortWrite
	}
	return b.Buffer.Write(p)
}

func run(ctx context.Context, client *ssh.Client, line string) ([]byte, error) {
	s, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	defer func() { _ = s.Close() }()
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	defer context.AfterFunc(ctx, func() { _ = s.Close() })()
	var out, errs capped
	s.Stdout, s.Stderr = &out, &errs
	if err := s.Run(line); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if said := strings.Join(strings.Fields(errs.String()+" "+out.String()), " "); said != "" {
			return nil, errors.New(said[:min(len(said), 200)])
		}
		return nil, err
	}
	return out.Bytes(), nil
}

// Fetch runs the commands one after the other over one connection.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	client, err := c.dial(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = client.Close() }()
	defer context.AfterFunc(ctx, func() { _ = client.Close() })()
	cmds := always
	if collector.HealthDue(ctx, c.cfg.Name) {
		cmds = slices.Concat(always, withHealth)
	}
	raw := collector.Raw{}
	var missing []string
	for i, cmd := range cmds {
		b, err := run(ctx, client, cmd.line)
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case err != nil && i == 0:
			return nil, fmt.Errorf("storwize: %w", err)
		case err != nil:
			missing = append(missing, cmd.name+": "+strings.ToValidUTF8(err.Error(), ""))
		default:
			raw[File(cmd.name)] = b
		}
	}
	if len(missing) > 0 {
		raw[FileMissing] = []byte(strings.Join(missing, "\n") + "\n")
	}
	return raw, nil
}
