package logs

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/logs/logparse"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/safe"
)

const maxMessage = 16 << 10

// Listener receives syslog over UDP and TCP (RFC 6587: octet counting or
// newline framing) and hands each message to Handle.
type Listener struct {
	Addr   string         // host:port, used for both UDP and TCP
	Allow  []netip.Prefix // senders accepted; empty = any
	Rate   int            // messages per second per sender (burst = 5×); 0 = 200
	Handle func(model.LogEntry)
	Log    *slog.Logger
	// KeepDebug stores debug lines (cron, PAM sessions, timers); off by default.
	KeepDebug bool
	// MinLevel: lines no rule recognises are kept only at this severity or
	// above (default notice), so an app's routine chatter doesn't bury what
	// matters. Recognised lines (sign-ins, SSH, sudo, failures…) are always kept.
	MinLevel model.Severity
	Now      func() time.Time
	Loc      *time.Location

	mu      sync.Mutex
	buckets map[string]*bucket
	dropped map[string]int
}

type bucket struct {
	tokens float64
	last   time.Time
}

// Run listens until ctx ends. It returns an error only if neither socket opens.
func (l *Listener) Run(ctx context.Context) error {
	if l.Log == nil {
		l.Log = slog.Default()
	}
	if l.Now == nil {
		l.Now = time.Now
	}
	if l.Loc == nil {
		l.Loc = time.Local
	}
	if l.Rate <= 0 {
		l.Rate = 200
	}
	l.buckets, l.dropped = map[string]*bucket{}, map[string]int{}
	var lc net.ListenConfig
	pc, uerr := lc.ListenPacket(ctx, "udp", l.Addr)
	ln, terr := lc.Listen(ctx, "tcp", l.Addr)
	if uerr != nil && terr != nil {
		return errors.Join(uerr, terr)
	}
	var wg sync.WaitGroup
	if uerr == nil {
		l.Log.Info("syslog: listening", "proto", "udp", "addr", pc.LocalAddr().String())
		wg.Go(func() { l.udp(pc) })
	} else {
		l.Log.Warn("syslog: UDP not listening", "addr", l.Addr, "err", uerr)
	}
	if terr == nil {
		l.Log.Info("syslog: listening", "proto", "tcp", "addr", ln.Addr().String())
		wg.Go(func() { l.tcp(ctx, ln) })
	} else {
		l.Log.Warn("syslog: TCP not listening", "addr", l.Addr, "err", terr)
	}
	go l.reportDrops(ctx)
	<-ctx.Done()
	if pc != nil {
		_ = pc.Close()
	}
	if ln != nil {
		_ = ln.Close()
	}
	wg.Wait()
	return nil
}

func (l *Listener) allowed(ip netip.Addr) bool {
	if len(l.Allow) == 0 {
		return true
	}
	for _, p := range l.Allow {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// take spends one token of sender's budget.
func (l *Listener) take(sender string) bool {
	now := l.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.buckets[sender]
	burst := float64(5 * l.Rate)
	if b == nil {
		if len(l.buckets) > 4096 {
			l.buckets = map[string]*bucket{}
		}
		b = &bucket{tokens: burst, last: now}
		l.buckets[sender] = b
	}
	b.tokens = min(burst, b.tokens+now.Sub(b.last).Seconds()*float64(l.Rate))
	b.last = now
	if b.tokens < 1 {
		l.dropped[sender]++
		return false
	}
	b.tokens--
	return true
}

func (l *Listener) reportDrops(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		l.mu.Lock()
		d := l.dropped
		l.dropped = map[string]int{}
		l.mu.Unlock()
		for s, n := range d {
			l.Log.Warn("syslog: sender over its rate; messages dropped", "sender", s, "dropped", n, "rate", l.Rate)
		}
	}
}

func (l *Listener) handle(sender netip.Addr, line string) {
	s := sender.String()
	if strings.TrimSpace(line) == "" || !l.take(s) {
		return
	}
	now := l.Now().UTC()
	var e model.LogEntry
	if safe.Do(l.Log, "reading a syslog message", func() error { e = logparse.ParseSyslog(line, now, l.Loc).Entry(s, now); return nil }) != nil {
		return
	}
	if e.Severity == model.SevDebug && !l.KeepDebug {
		return
	}
	if l.MinLevel != "" && logparse.Unclassified(&e) && e.Severity.Rank() < l.MinLevel.Rank() {
		return
	}
	l.Handle(e)
}

func (l *Listener) udp(pc net.PacketConn) {
	buf := make([]byte, 64<<10)
	for {
		n, addr, err := pc.ReadFrom(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		ap, err := netip.ParseAddrPort(addr.String())
		if err != nil || !l.allowed(ap.Addr().Unmap()) {
			continue
		}
		msg := string(buf[:min(n, maxMessage)])
		// Some senders pack several lines into one datagram.
		for _, line := range strings.Split(msg, "\n") {
			l.handle(ap.Addr().Unmap(), line)
		}
	}
}

const (
	maxConns      = 128
	maxSenderConn = 32 // of them from one address, so one sender can't shut the others out
	idleConn      = 10 * time.Minute
)

func (l *Listener) tcp(ctx context.Context, ln net.Listener) {
	sem := make(chan struct{}, maxConns)
	var wg sync.WaitGroup
	defer wg.Wait()
	var mu sync.Mutex
	open := map[netip.Addr]int{}
	for {
		c, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		ap, err := netip.ParseAddrPort(c.RemoteAddr().String())
		if err != nil || !l.allowed(ap.Addr().Unmap()) {
			_ = c.Close()
			continue
		}
		sender := ap.Addr().Unmap()
		mu.Lock()
		full := open[sender] >= maxSenderConn
		if !full {
			select {
			case sem <- struct{}{}:
				open[sender]++
			default:
				full = true // too many senders at once
			}
		}
		mu.Unlock()
		if full {
			_ = c.Close()
			continue
		}
		wg.Go(func() {
			defer func() {
				mu.Lock()
				if open[sender]--; open[sender] <= 0 {
					delete(open, sender)
				}
				mu.Unlock()
				<-sem
			}()
			stop := context.AfterFunc(ctx, func() { _ = c.Close() })
			defer stop()
			defer func() { _ = c.Close() }()
			l.stream(sender, c)
		})
	}
}

// frameLen reads a frame's "LEN SP". A length is a few digits: a sender that
// goes on without a space is cut off, not kept in memory (decision 0131).
func frameLen(r *bufio.Reader) (int, bool) {
	n := 0
	for {
		b, err := r.ReadByte()
		switch {
		case err != nil:
			return 0, false
		case b == ' ':
			return n, n > 0
		case b < '0' || b > '9':
			return 0, false
		}
		if n = n*10 + int(b-'0'); n > maxMessage {
			return 0, false
		}
	}
}

// stream reads one TCP connection: "LEN SP MSG" frames or newline-ended lines.
// A connection idle for 10 minutes is closed (senders reconnect).
func (l *Listener) stream(sender netip.Addr, c net.Conn) {
	r := bufio.NewReaderSize(c, maxMessage)
	for {
		_ = c.SetReadDeadline(time.Now().Add(idleConn))
		b, err := r.Peek(1)
		if err != nil {
			return
		}
		if b[0] >= '1' && b[0] <= '9' { // octet counting
			n, ok := frameLen(r)
			if !ok {
				return
			}
			buf := make([]byte, n)
			if _, err := io.ReadFull(r, buf); err != nil {
				return
			}
			l.handle(sender, string(buf))
			continue
		}
		line, err := r.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			l.handle(sender, string(line))
			for errors.Is(err, bufio.ErrBufferFull) { // drop the rest of an over-long line
				_, err = r.ReadSlice('\n')
			}
			continue
		}
		if len(line) > 0 {
			l.handle(sender, string(line))
		}
		if err != nil {
			return
		}
	}
}
