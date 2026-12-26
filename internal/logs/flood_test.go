package logs

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// One sender can neither fill the memory nor take every connection
// (decision 0131).
func TestSyslogSenderIsLimited(t *testing.T) {
	addr := freeAddr(t)
	var got sink
	l := &Listener{Addr: addr, Handle: got.add, Log: slog.New(slog.DiscardHandler)}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- l.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	dial := func() net.Conn {
		t.Helper()
		var c net.Conn
		waitFor(t, "listener", func() (ok bool) {
			var err error
			c, err = net.Dial("tcp", addr)
			return err == nil
		})
		t.Cleanup(func() { _ = c.Close() })
		return c
	}
	closed := func(c net.Conn) bool {
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		_, err := c.Read(make([]byte, 1))
		return err != nil && !errors.Is(err, os.ErrDeadlineExceeded)
	}

	// A length that never ends is no length: the connection is closed.
	c := dial()
	_, _ = io.Copy(c, bytes.NewReader(bytes.Repeat([]byte("1"), 1<<20)))
	if !closed(c) {
		t.Error("a sender of endless digits is still connected")
	}

	// Connections beyond the limit per sender are closed; the earlier ones work.
	var conns []net.Conn
	for range maxSenderConn {
		conns = append(conns, dial())
	}
	if !closed(dial()) {
		t.Errorf("one sender has more than %d connections", maxSenderConn)
	}
	_, _ = io.WriteString(conns[0], "<13>Nov 22 10:00:02 host-02 kernel: eth0: Link is Down\n")
	waitFor(t, "a message on an allowed connection", func() bool { return len(got.all()) == 1 })
}

// A flood of received messages leaves room for Rackward's own records.
func TestWriterKeepsOwnRecordsInAFlood(t *testing.T) {
	st := openStore(t)
	w := &Writer{Store: st, Log: slog.New(slog.DiscardHandler)}
	now := time.Now().UTC()
	for range writerBuffer + 100 {
		w.Record(model.LogEntry{TS: now, Origin: model.OriginSyslog, Category: model.LogSystem, Severity: model.SevInfo, Message: "junk"})
	}
	w.Record(model.LogEntry{TS: now, Origin: model.OriginRackward, Category: model.LogLogin, Severity: model.SevWarning, Message: "Sign-in failed"})
	if n := w.dropped.Load(); n != 100 {
		t.Errorf("%d dropped, want the 100 received ones too many", n)
	}
	if len(w.own) != 1 {
		t.Error("the sign-in wasn't queued")
	}
}
